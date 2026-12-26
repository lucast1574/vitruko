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
