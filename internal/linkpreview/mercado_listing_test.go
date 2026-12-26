package linkpreview

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const mandoURL = "https://www.mercadolibre.com.pe/mando-nacon-revolution-5-pro-wireless-camuflado-gris/up/MPEU3472445177"
const caseURL = "https://www.mercadolibre.com.pe/case-msi-mag-pano-110r-pz-mini-itx-micro-atx-atx-mid-tower-negro/p/MPE59413237?pdp_filters=item_id%3AMPE1102341606"

func TestListingAfterVerification(t *testing.T) {
	for _, raw := range []string{mandoURL, caseURL} {
		calls := 0
		client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			res := &http.Response{Request: r, StatusCode: 200, Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}}
			var html string
			switch calls {
			case 1:
				html = `<meta property="og:type" content="meli-pe:product"><meta property="og:title" content="Original"><meta property="og:url" content="` + raw + `">`
			case 2:
				res.StatusCode = 302
				res.Header.Set("Location", "/gz/account-verification")
			case 3:
				expected := "https://listado.mercadolibre.com.pe/" + strings.Split(raw, "/")[3]
				if r.URL.String() != expected || !strings.HasPrefix(r.UserAgent(), "Vitruko/") {
					t.Fatal(r.URL)
				}
				html = `<script type="application/ld+json">{"@type":"ItemList","itemListElement":[{"@type":"ListItem","item":{"@type":"Product","name":"Otro","offers":{"price":5,"priceCurrency":"PEN"}}},{"@type":"ListItem","item":{"@type":"Product","name":"Test","offers":{"@type":"Offer","url":"` + raw + `","price":148.20,"priceCurrency":"PEN","availability":"https://schema.org/InStock"}}}]}</script>`
			default:
				t.Fatal("unexpected lookup")
			}
			res.Body = io.NopCloser(strings.NewReader(html))
			return res, nil
		})}
		card, err := fetchWithClient(context.Background(), raw, client)
		card = Complete(card)
		if err != nil || calls != 3 || card.Title != "Original" || card.URL != raw || card.Price == nil || *card.Price != (Price{"148.20", "PEN"}) || card.Availability != "in_stock" || card.Quality.FieldSources["price"] != "json_ld" || slices.Contains(card.Quality.Warnings, "price_not_in_metadata") {
			t.Fatal(card, err)
		}
	}
}

func TestListingRequiresUnambiguousOffer(t *testing.T) {
	const exact = `<div itemprop="offers" itemscope itemtype="https://schema.org/Offer"><link itemprop="url" href="` + caseURL + `"><meta itemprop="priceCurrency" content="PEN"><meta itemprop="price" content="234.56"></div>`
	match := mercadoListingPrice([]byte(exact), caseURL)
	if match.Price == nil || match.Price.Amount != "234.56" {
		t.Fatal(match)
	}
	for _, body := range []string{
		strings.Replace(exact, "MPE1102341606", "MPE1102341607", 1),
		strings.Replace(exact, "?pdp_filters=item_id%3AMPE1102341606", "", 1),
		strings.Replace(exact, "PEN", "", 1),
		exact + strings.Replace(exact, "234.56", "12", 1),
		`<a href="` + caseURL + `">S/ 25 por cuota</a>`,
		`<script type="application/ld+json">{"@type":"Product","url":"` + caseURL + `","offers":{"price":123,"priceCurrency":"PEN"}}</script>`,
	} {
		if m := mercadoListingPrice([]byte(body), caseURL); m.Price != nil {
			t.Fatal(body, m)
		}
	}
}
