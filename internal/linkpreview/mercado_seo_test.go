package linkpreview

import (
	"slices"
	"strings"
	"testing"
)

func TestMercadoHeadSEO(t *testing.T) {
	const base = "https://www.mercadolibre.com.pe/mando/p/MPE15159793"
	const head = `<meta property="og:type" content="website"><meta property="og:type" content="meli-pe:product"><meta property="og:title" content="Mando"><meta property="og:url" content="` + base + `">`
	const offer = `<meta itemprop="price" content="189.90"><meta itemprop="priceCurrency" content="PEN">`
	parse := func(s string) Metadata { return Complete(Parse(strings.NewReader(s), base)) }
	bare := parse(head + `<body>S/ 49 por cuota`)
	if !bare.Quality.ProductDetected || bare.Price != nil || !slices.Contains(bare.Quality.Warnings, "price_not_in_metadata") {
		t.Fatal(bare)
	}
	got := parse(head + offer)
	if got.Price == nil || got.Price.Amount != "189.90" || got.Price.Currency != "PEN" {
		t.Fatal(got)
	}
	for _, s := range []string{head + "<body>" + offer, head + offer + `<meta itemprop="price" content="50">`, strings.Replace(head, base, base+"2", 1) + offer, head + `<meta itemprop="price" content="49">`} {
		if parse(s).Price != nil {
			t.Fatal("unconfirmed offer", s)
		}
	}
	existing := parse(head + offer + `<meta property="product:price:amount" content="129"><meta property="product:price:currency" content="PEN">`)
	if existing.Price == nil || existing.Price.Amount != "129" || existing.Quality.FieldSources["price"] != "product_meta" {
		t.Fatal(existing)
	}
}
