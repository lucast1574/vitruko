package platform

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lucast1574/vitruko/internal/linkpreview"
)

func TestPriceRefreshAndIsolation(t *testing.T) {
	p := databasePlatform(t)
	_, cookie := signupTest(t, p)
	key, kid := keyTest(t, p, cookie)
	other, _ := keyTest(t, p, cookie)
	ctx := context.Background()
	track := p.track(ctx, kid)
	raw := "https://store.example/item?variant=1"
	m := linkpreview.Metadata{Price: &linkpreview.Price{Amount: "100.00", Currency: "PEN"}, Availability: "in_stock"}
	m.Quality.ExtractedAt = time.Now().Add(-8 * time.Hour).UTC().Format(time.RFC3339)
	id, err := track(raw, m)
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	if again, err := track(raw, m); err != nil || again != id {
		t.Fatal(again, err)
	}
	if skip, err := track(raw+"&token=private", m); skip != "" || err != nil {
		t.Fatal("saved signed link")
	}
	list := func(k string) []any {
		w, data := callHTTP(p, "POST", "/v1/prices", `{"ids":["`+id+`"]}`, nil, k)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		return data["items"].([]any)
	}
	if len(list(other)) != 0 {
		t.Fatal("cross-key read")
	}
	refresh := func(fail bool) {
		t.Helper()
		_, err := p.db.Exec("UPDATE tracked_prices SET due=now()-interval '1 day' WHERE id=$1", id)
		if err != nil {
			t.Fatal(err)
		}
		err = p.refreshOne(ctx, func(ctx context.Context, url string) (linkpreview.Metadata, bool, error) {
			if url != raw {
				t.Fatal("variant lost")
			}
			if fail {
				return linkpreview.Metadata{}, false, errors.New("offline")
			}
			next := m
			next.Price = &linkpreview.Price{Amount: "300.00", Currency: "PEN"}
			next.Quality.ExtractedAt = time.Now().UTC().Format(time.RFC3339)
			return next, false, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, fail := range []bool{false, true} {
		refresh(fail)
		if _, err := track(raw, m); err != nil {
			t.Fatal(err)
		}
		item := list(key)[0].(map[string]any)
		if item["price"].(map[string]any)["amount"] != "300.00" || item["stale"] != fail {
			t.Fatal(item)
		}
	}
	for _, k := range []string{other, key} {
		w, _ := callHTTP(p, "POST", "/v1/untrack", `{"trackingId":"`+id+`"}`, nil, k)
		if w.Code != 200 || (len(list(key)) == 0) != (k == key) {
			t.Fatal("unexpected deletion")
		}
	}
}
