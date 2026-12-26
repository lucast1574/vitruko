package linkpreview

import (
	"net/url"
	"strings"
)

// Some Mercado Libre share pages identify the product with a country-specific
// Open Graph type, even when the first og:type is just "website".
type mercadoSEO struct {
	product                     bool
	canonical, amount, currency string
	ambiguous                   bool
}

func (m *mercadoSEO) read(property, prop, content string) {
	content = strings.TrimSpace(content)
	if property == "og:type" && strings.HasPrefix(content, "meli-") && strings.HasSuffix(content, ":product") {
		m.product = true
	}
	var field *string
	switch {
	case property == "og:url":
		field = &m.canonical
	case prop == "price":
		field = &m.amount
	case prop == "pricecurrency":
		field = &m.currency
	default:
		return
	}
	if *field != "" && *field != content {
		m.ambiguous = true
	}
	*field = content
}

func (m mercadoSEO) fill(out *Metadata, page *url.URL) {
	if !m.product || m.ambiguous || !sameProductURL(m.canonical, page.String()) || len(out.warnings) > 0 {
		return
	}
	out.detected = true
	// A generic catalog price is not proof of the selected seller's offer.
	if page.RawQuery == "" {
		out.Price = price(m.amount, m.currency)
	}
	if out.Price != nil {
		setSource(out, "price", "microdata")
	} else {
		out.warnings = append(out.warnings, "price_not_in_metadata")
	}
}

// Unscoped meta tags cannot disambiguate sellers. JSON-LD offers have
// already been checked against the listing by selectProduct.
func (m mercadoSEO) validatePrice(out *Metadata, page *url.URL) {
	if out.Price == nil || out.sources["price"] == "json_ld" {
		return
	}
	q := page.Query()
	if q.Has("pdp_filters") || q.Has("wid") || (m.canonical != "" && !sameProductURL(m.canonical, page.String())) {
		out.Price = nil
	}
}

// A catalog URL can identify multiple listings. An explicit item selection
// needs proof on the offer itself, even when the parent Product URL matches.
func mercadoOfferMatches(page *url.URL, offer map[string]any) bool {
	q := page.Query()
	raw := stringValue(offer["url"])
	if raw == "" && !q.Has("pdp_filters") && !q.Has("wid") {
		return true
	}
	return sameProductURL(raw, page.String())
}
