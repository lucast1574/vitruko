package linkpreview

import (
	"strings"
	"testing"
)

func TestVisibleListingPrice(t *testing.T) {
	const card = `<div class="poly-card poly-card--grid">
 <a class="poly-component__title" href="URL">Producto</a>
 <s class="andes-money-amount">Antes S/ 999</s>
 <div class="poly-price__current"><span class="andes-money-amount" aria-label="231 soles con 5 centavos">
 <span class="andes-money-amount__currency-symbol">S/</span>
 <span class="andes-money-amount__fraction">231</span>
 <span class="andes-money-amount__cents">05</span></span></div>
 <span class="andes-money-amount">6 cuotas de S/ 39</span>
 <span>S/ 210 con cupón</span></div>`
	for _, raw := range []string{mandoURL, caseURL} {
		body := strings.Replace(card, "URL", raw, 1)
		got := mercadoListingPrice([]byte(body), raw)
		if got.Price == nil || *got.Price != (Price{"231.05", "PEN"}) || got.sources["price"] != "mercado_listing" {
			t.Fatal(got)
		}
		for _, invalid := range []string{
			strings.Replace(body, "231 soles", "232 soles", 1),
			strings.Replace(body, "S/</span>", "USD</span>", 1),
			strings.Replace(body, "poly-price__current", "poly-price__installments", 1),
			strings.Replace(body, "05</span>", "50</span>", 1),
			body + strings.ReplaceAll(body, "231", "249"),
		} {
			if m := mercadoListingPrice([]byte(invalid), raw); m.Price != nil {
				t.Fatal(m.Price)
			}
		}
	}
	catalog, _, _ := strings.Cut(caseURL, "?")
	if !mercadoCardMatches(catalog+"#wid=MPE1102341606", caseURL) || mercadoCardMatches(catalog, caseURL) || mercadoCardMatches(catalog+"#wid=MPE1102341607", caseURL) || mercadoCardMatches(strings.Replace(mandoURL, "3472445177", "3481150709", 1), mandoURL) {
		t.Fatal("listing identity")
	}
}

func TestWholeSoles(t *testing.T) {
	const markup = `<article class="poly-card">
 <a class="poly-component__title" href="https://www.mercadolibre.com.pe/mando/up/MPEU3472445177">Mando</a>
 <div class="poly-price__current"><span class="andes-money-amount" aria-label="1.234 soles">
 <span class="andes-money-amount__currency-symbol">S/</span>
 <span class="andes-money-amount__fraction">1.234</span></span></div></article>`
	got := mercadoListingPrice([]byte(markup), mandoURL)
	if got.Price == nil || *got.Price != (Price{"1234", "PEN"}) {
		t.Fatal(got)
	}
}
