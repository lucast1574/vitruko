package linkpreview

import (
	"bytes"
	"context"
	"errors"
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
	body, err := mercadoHTML(ctx, pageClient, card.URL)
	var page Metadata
	switch err {
	case errVerification:
		card.warnings = append(card.warnings, "store_verification_required")
	case nil:
		page = Parse(bytes.NewReader(body), card.URL)
		if len(page.warnings) > 0 && !slices.Contains(page.warnings, "price_not_in_metadata") {
			return
		}
		if page.Price != nil && (!page.detected || !usefulTitle(page.Title, card.URL)) {
			return
		}
	default:
		return
	}
	if page.Price == nil {
		listing := mercadoListingURL(card.URL)
		if listing == "" || page.Availability == "out_of_stock" || page.Availability == "discontinued" {
			return
		}
		body, err := mercadoHTML(ctx, pageClient, listing)
		if err == errVerification {
			card.warnings = append(card.warnings, "listing_verification_required")
		}
		if err != nil {
			return
		}
		page = mercadoListingPrice(body, card.URL)
		if page.Price == nil {
			return
		}
	}
	card.Price = page.Price
	setSource(card, "price", page.sources["price"])
	card.warnings = slices.DeleteFunc(card.warnings, func(w string) bool { return w == "price_not_in_metadata" })
	if page.Availability != "unknown" {
		card.Availability = page.Availability
		setSource(card, "availability", page.sources["availability"])
	}
}

var errVerification = errors.New("store verification required")

// A verification redirect has no product HTML. Never request the challenge.
func mercadoHTML(ctx context.Context, client *http.Client, raw string) ([]byte, error) {
	res, err := client.Do(productRequest(ctx, raw))
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if next, err := res.Location(); err == nil && next.Path == "/gz/account-verification" {
		return nil, errVerification
	}
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("Content-Type"), "text/html") {
		return nil, errors.New("no public product HTML")
	}
	return readHTML(res)
}
