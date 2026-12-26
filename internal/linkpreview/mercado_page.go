package linkpreview

import (
	"bytes"
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Only supplement a confirmed, unpriced share preview. Never follow a login
// redirect or let an optional lookup discard the original product card.
func completeMercadoPrice(ctx context.Context, client *http.Client, card *Metadata) {
	if card.Price != nil || !slices.Contains(card.warnings, "price_not_in_metadata") || card.Availability == "out_of_stock" || card.Availability == "discontinued" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	pageClient := &http.Client{Transport: client.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := pageClient.Do(productRequest(ctx, card.URL))
	if err != nil {
		return
	}
	defer res.Body.Close()
	if next, err := res.Location(); err == nil && next.Path == "/gz/account-verification" {
		card.warnings = append(card.warnings, "store_verification_required")
		return
	}
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("Content-Type"), "text/html") {
		return
	}
	body, err := readHTML(res)
	if err != nil {
		return
	}
	page := Parse(bytes.NewReader(body), card.URL)
	if page.Price == nil || len(page.warnings) > 0 || !page.detected || !usefulTitle(page.Title, card.URL) {
		return
	}
	card.Price = page.Price
	setSource(card, "price", page.sources["price"])
	card.warnings = slices.DeleteFunc(card.warnings, func(w string) bool { return w == "price_not_in_metadata" })
	if page.Availability != "unknown" {
		card.Availability = page.Availability
		setSource(card, "availability", page.sources["availability"])
	}
}
