package linkpreview

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestMercadoPriceSupplement(t *testing.T) {
	const controller = "https://www.mercadolibre.com.pe/mando/up/MPEU3472445177"
	const catalog = "https://www.mercadolibre.com.pe/case/p/MPE59413237"
	const selected = catalog + "?pdp_filters=item_id%3AMPE1102341606"
	const meta = `<meta property="product:price:amount" content="89.90"><meta property="product:price:currency" content="PEN">`
	const offer = `<script type="application/ld+json">{"@type":"Product","name":"Case","url":"` + catalog + `","offers":[{"url":"` + catalog + `","price":5,"priceCurrency":"PEN"},{"url":"` + selected + `","price":129.90,"priceCurrency":"PEN","availability":"InStock"}]}</script>`
	for _, tc := range []struct {
		name, raw, initial, extra, amount string
		status                            int
	}{
		{"existing", controller, meta, "", "89.90", 0},
		{"public page", controller, "", "<title>Mando</title>" + meta, "89.90", 200},
		{"selected offer", selected, "", offer, "129.90", 200},
		{"generic preview", selected, meta, offer, "129.90", 200},
		{"mismatched canonical", controller, "", `<title>Otro</title><meta property="og:url" content="/otro">` + meta, "", 200},
		{"other seller", selected, "", strings.ReplaceAll(offer, "1102341606", "1102341607"), "", 200},
		{"generic price", selected, "", "<title>Case</title>" + meta, "", 200},
		{"installments", controller, "", "<title>Mando</title>6 cuotas de S/ 20", "", 200},
		{"challenge", selected, "", offer, "", 302},
		{"busy", controller, "", meta, "", 429},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls == 3 && r.URL.String() == mercadoListingURL(tc.raw) && tc.amount == "" && tc.status != 429 {
					return &http.Response{Request: r, StatusCode: 302, Header: http.Header{"Location": {"/gz/account-verification"}}, Body: http.NoBody}, nil
				}
				if r.URL.String() != tc.raw || calls > 2 {
					t.Fatal(r.URL, calls)
				}
				h := http.Header{"Content-Type": {"text/html; charset=utf-8"}}
				status, body := tc.status, tc.extra
				if calls == 1 {
					status = 200
					body = `<meta property="og:type" content="meli-pe:product"><meta property="og:title" content="Original"><meta property="og:image" content="/photo.jpg"><meta property="og:url" content="` + tc.raw + `">` + tc.initial
				} else if !strings.HasPrefix(r.UserAgent(), "Vitruko/") || r.Header.Get("Cookie") != "" {
					t.Fatal("unexpected request profile")
				}
				if status == 302 {
					h.Set("Location", "/gz/account-verification")
				}
				return &http.Response{Request: r, StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			m, err := fetchWithClient(context.Background(), tc.raw, client)
			m = Complete(m)
			if err != nil || m.Title != "Original" || m.ImageURL == "" || (calls == 1) != (tc.status == 0) {
				t.Fatal(m, calls, err)
			}
			if slices.Contains(m.Quality.Warnings, "listing_verification_required") != (calls == 3) || (tc.status == 302 && calls != 3) {
				t.Fatal(m.Quality, calls)
			}
			if slices.Contains(m.Quality.Warnings, "store_verification_required") != (tc.status == 302) {
				t.Fatal(m.Quality)
			}
			if tc.amount == "" {
				if m.Price != nil || !slices.Contains(m.Quality.Warnings, "price_not_in_metadata") {
					t.Fatal(m)
				}
			} else if m.Price == nil || m.Price.Amount != tc.amount || m.Price.Currency != "PEN" || len(m.Quality.Warnings) != 0 || m.Quality.FieldSources["price"] == "" {
				t.Fatal(m)
			}
		})
	}
}
