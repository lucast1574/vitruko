package linkpreview

import (
	"bytes"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

var mercadoPath = regexp.MustCompile(`^/([a-z0-9]+(?:-[a-z0-9]+)*)/((?:up/MPEU|p/MPE)[0-9]+)/?$`)

// Derive only a public search slug. Never forward the original query or
// fetch a URL supplied by a result, script or redirect.
func mercadoListingURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host != "www.mercadolibre.com.pe" {
		return ""
	}
	parts := mercadoPath.FindStringSubmatch(u.Path)
	if parts == nil || len(parts[1]) > 200 {
		return ""
	}
	return "https://listado.mercadolibre.com.pe/" + parts[1]
}

// A listing may contain recommendations, unrelated variants and several
// sellers. Only an absolute offer URL can prove a selected seller.
func mercadoListingPrice(body []byte, target string) Metadata {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return Metadata{}
	}
	var result Metadata
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		for _, hit := range listingOffers(n, target) {
			if hit.Availability == "out_of_stock" || hit.Availability == "discontinued" {
				return Metadata{}
			}
			if hit.Price == nil {
				continue
			}
			if result.Price != nil && *result.Price != *hit.Price {
				return Metadata{}
			}
			result = hit
		}
	}
	return result
}

func listingOffers(n *html.Node, target string) []Metadata {
	switch {
	case hasClass(n, "poly-card"):
		return []Metadata{mercadoCardOffer(n, target)}
	case n.Data == "script" && strings.EqualFold(attribute(n, "type"), "application/ld+json") && n.FirstChild != nil:
		var hits []Metadata
		for _, product := range decodeProducts(n.FirstChild.Data, "itemListElement", "item") {
			hits = append(hits, listingProduct(product, target))
		}
		return hits
	case attribute(n, "itemtype") == "https://schema.org/Offer" && attribute(n, "itemprop") == "offers":
		if NormalizeURL(microValueFor(n, "url")) != target {
			return nil
		}
		offer := Metadata{
			Price:        price(microValueFor(n, "price"), microValueFor(n, "priceCurrency")),
			Availability: availability(microValueFor(n, "availability")),
		}
		return []Metadata{sourced(offer, "microdata")}
	}
	return nil
}

func listingProduct(product map[string]any, target string) Metadata {
	offer, warning := selectOffer(product["offers"], target)
	if warning != "" || offer == nil {
		return Metadata{}
	}
	raw := stringValue(offer["url"])
	if raw == "" {
		raw = stringValue(product["url"])
	}
	if NormalizeURL(raw) != target {
		return Metadata{}
	}
	return selectProduct([]map[string]any{product}, target)
}
