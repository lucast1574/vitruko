package platform

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/lucast1574/vitruko/internal/extractapi"
	"github.com/lucast1574/vitruko/internal/linkpreview"
)

const priceInterval = 6 * time.Hour

// Never schedule a signed/private URL for repeated requests.
func trackable(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || !linkpreview.ValidURL(raw) {
		return false
	}
	for param := range u.Query() {
		name := strings.ToLower(param)
		for _, s := range []string{"token", "secret", "password", "signature", "credential", "auth", "session", "api_key", "apikey"} {
			if strings.Contains(name, s) {
				return false
			}
		}
		if name == "key" || name == "sig" || name == "code" {
			return false
		}
	}
	return true
}

func (p *Platform) track(ctx context.Context, key string) extractapi.Tracker {
	return func(raw string, m linkpreview.Metadata) (string, error) {
		if !trackable(raw) {
			return "", nil
		}
		at, err := time.Parse(time.RFC3339, m.Quality.ExtractedAt)
		if err != nil {
			return "", err
		}
		var price linkpreview.Price
		if m.Price != nil {
			price = *m.Price
		}
		var id string
		// Cache hits must not push the next check forward or undo a newer observation.
		err = p.db.QueryRowContext(ctx, `INSERT INTO tracked_prices AS t
 (key_id,url,url_hash,amount,currency,availability,priced_at,attempted_at,due,failures)
 VALUES($1,$2,$3,NULLIF($4,''),NULLIF($5,''),$6,CASE WHEN $4<>'' THEN $7::timestamptz END,$7,$8,CASE WHEN $4='' THEN 1 ELSE 0 END)
 ON CONFLICT(key_id,url_hash) DO UPDATE SET
 amount=coalesce(excluded.amount,t.amount),currency=coalesce(excluded.currency,t.currency),
 availability=excluded.availability,priced_at=coalesce(excluded.priced_at,t.priced_at),
 attempted_at=excluded.attempted_at,due=excluded.due,failures=excluded.failures
 WHERE excluded.attempted_at>t.attempted_at RETURNING id::text`,
			key, raw, digest(raw), price.Amount, price.Currency, m.Availability, at, at.Add(priceInterval)).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			err = p.db.QueryRowContext(ctx, "SELECT id::text FROM tracked_prices WHERE key_id=$1 AND url_hash=$2", key, digest(raw)).Scan(&id)
		}
		return id, err
	}
}

type trackedPrice struct {
	ID           string             `json:"trackingId"`
	URL          string             `json:"url"`
	Price        *linkpreview.Price `json:"price"`
	Availability string             `json:"availability"`
	PricedAt     *time.Time         `json:"pricedAt"`
	AttemptedAt  time.Time          `json:"attemptedAt"`
	Stale        bool               `json:"stale"`
}

func (p *Platform) prices(w http.ResponseWriter, r *http.Request, key string) {
	var in struct {
		After string   `json:"after"`
		IDs   []string `json:"ids"`
	}
	if decode(w, r, &in) != nil || len(in.IDs) > 100 || (in.IDs != nil && len(in.IDs) == 0) {
		problem(w, 400, "invalid_body", "Usa {} o envía entre 1 y 100 identificadores.")
		return
	}
	var after int64
	if in.After != "" {
		var err error
		after, err = strconv.ParseInt(in.After, 10, 64)
		if err != nil || after < 0 {
			problem(w, 400, "invalid_cursor", "Cursor inválido.")
			return
		}
	}
	rows, err := p.db.QueryContext(r.Context(), `SELECT id::text,url,coalesce(amount,''),coalesce(currency,''),availability,priced_at,attempted_at,
 failures>0 OR priced_at IS NULL OR priced_at < now()-interval '7 hours'
 FROM tracked_prices WHERE key_id=$1 AND id>$2 AND ($3::text[] IS NULL OR id::text=ANY($3)) ORDER BY tracked_prices.id LIMIT 101`, key, after, in.IDs)
	if err != nil {
		problem(w, 503, "prices_unavailable", "No se pudieron consultar los precios.")
		return
	}
	defer rows.Close()
	items := []trackedPrice{}
	next := ""
	for rows.Next() {
		if len(items) == 100 {
			next = items[99].ID
			break
		}
		var item trackedPrice
		var price linkpreview.Price
		if err = rows.Scan(&item.ID, &item.URL, &price.Amount, &price.Currency, &item.Availability, &item.PricedAt, &item.AttemptedAt, &item.Stale); err != nil {
			break
		}
		if price.Amount != "" {
			item.Price = &price
		}
		items = append(items, item)
	}
	if err != nil || rows.Err() != nil {
		problem(w, 503, "prices_unavailable", "No se pudieron consultar los precios.")
		return
	}
	reply(w, 200, map[string]any{"items": items, "next": next})
}

func (p *Platform) untrack(w http.ResponseWriter, r *http.Request, key string) {
	var in struct {
		ID string `json:"trackingId"`
	}
	if decode(w, r, &in) != nil || in.ID == "" {
		problem(w, 400, "invalid_body", "Indica el trackingId.")
		return
	}
	if _, err := p.db.ExecContext(r.Context(), "DELETE FROM tracked_prices WHERE key_id=$1 AND id::text=$2", key, in.ID); err != nil {
		problem(w, 503, "prices_unavailable", "Reintenta.")
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}

type lookupPrice func(context.Context, string) (linkpreview.Metadata, bool, error)

// A short lease lets another instance recover after a restart without
// holding a transaction open while contacting a store.
func (p *Platform) refreshOne(ctx context.Context, lookup lookupPrice) error {
	var id int64
	var raw string
	var lease time.Time
	var failures int
	err := p.db.QueryRowContext(ctx, `WITH job AS (
 SELECT t.id FROM tracked_prices t JOIN api_keys k ON k.id=t.key_id JOIN users u ON u.id=k.user_id
 WHERE t.due<=now() AND NOT u.disabled AND k.revoked_at IS NULL AND 'extract'=ANY(k.scopes)
 ORDER BY t.due LIMIT 1 FOR UPDATE OF t SKIP LOCKED)
 UPDATE tracked_prices t SET due=now()+interval '1 minute' FROM job WHERE t.id=job.id
 RETURNING t.id,t.url,t.due,t.failures`).Scan(&id, &raw, &lease, &failures)
	if err != nil {
		return err
	}
	m, _, fetchErr := lookup(ctx, raw)
	now := time.Now().UTC()
	if fetchErr != nil || m.Price == nil {
		retry := now.Add(min(priceInterval, 30*time.Minute<<min(failures, 4)))
		var limited *linkpreview.SourceRateLimit
		if errors.As(fetchErr, &limited) && limited.Until.After(retry) {
			retry = limited.Until
		}
		_, err = p.db.ExecContext(ctx, `UPDATE tracked_prices SET attempted_at=$3,due=$4,failures=failures+1,availability=$5 WHERE id=$1 AND due=$2`, id, lease, now, retry, cmp.Or(m.Availability, "unknown"))
		return err
	}
	at, err := time.Parse(time.RFC3339, m.Quality.ExtractedAt)
	if err != nil {
		return err
	}
	_, err = p.db.ExecContext(ctx, `UPDATE tracked_prices SET amount=$3,currency=$4,availability=$5,priced_at=$6,attempted_at=$6,due=$7,failures=0 WHERE id=$1 AND due=$2`, id, lease, m.Price.Amount, m.Price.Currency, m.Availability, at, at.Add(priceInterval))
	return err
}

func (p *Platform) RefreshPrices(ctx context.Context, lookup lookupPrice) {
	for ctx.Err() == nil {
		err := p.refreshOne(ctx, lookup)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) && ctx.Err() == nil {
			slog.Warn("price refresh deferred")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}
