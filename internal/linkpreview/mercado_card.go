package linkpreview

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

func hasClass(n *html.Node, class string) bool {
	return slices.Contains(strings.Fields(attribute(n, "class")), class)
}

// Search results can shorten the slug. Keep both the product identifier and
// the complete normalized selection, including seller IDs carried in fragments.
func mercadoCardMatches(raw, target string) bool {
	a, err := url.Parse(NormalizeURL(raw))
	if err != nil || a.Scheme != "https" || a.User != nil || a.Host != "www.mercadolibre.com.pe" {
		return false
	}
	b, err := url.Parse(target)
	if err != nil || a.Host != b.Host || a.RawQuery != b.RawQuery {
		return false
	}
	x, y := mercadoPath.FindStringSubmatch(a.Path), mercadoPath.FindStringSubmatch(b.Path)
	return x != nil && y != nil && x[2] == y[2]
}

// Only read the current price component in a single result card. Coupons,
// previous prices and installment schedules are separate components.
func mercadoCardOffer(card *html.Node, target string) Metadata {
	link := singleComponent(card, "poly-component__title")
	if link == nil || link.Data != "a" || !mercadoCardMatches(attribute(link, "href"), target) {
		return Metadata{}
	}
	current := singleComponent(card, "poly-price__current")
	amount := singleComponent(current, "andes-money-amount")
	if amount == nil || amount.Data != "span" || hasClass(amount, "andes-money-amount--previous") {
		return Metadata{}
	}
	return sourced(Metadata{Price: mercadoSoles(amount), Availability: "unknown"}, "mercado_listing")
}

// Reject ambiguous markup and stop at nested cards.
func singleComponent(root *html.Node, class string) *html.Node {
	if root == nil {
		return nil
	}
	var found *html.Node
	budget := 512
	for n := range root.Descendants() {
		budget--
		if budget < 0 || hasClass(n, "poly-card") {
			return nil
		}
		if hasClass(n, class) {
			if found != nil {
				return nil
			}
			found = n
		}
	}
	return found
}

var solesLabel = regexp.MustCompile(`^([1-9][0-9]*|[1-9][0-9]{0,2}(?:[.,][0-9]{3})+|0) (?:sol|soles)(?: con ([0-9]{1,2}) centavos?)?$`)

// Require explicit Peruvian currency in both the accessible label and the
// visible amount. Never guess it from the domain or parse general page text.
func mercadoSoles(n *html.Node) *Price {
	label := solesLabel.FindStringSubmatch(strings.ToLower(strings.TrimSpace(attribute(n, "aria-label"))))
	if label == nil {
		return nil
	}
	symbol := nodeText(singleComponent(n, "andes-money-amount__currency-symbol"), 0)
	whole := nodeText(singleComponent(n, "andes-money-amount__fraction"), 0)
	cents := nodeText(singleComponent(n, "andes-money-amount__cents"), 0)
	if symbol != "S/" || whole != label[1] {
		return nil
	}
	value := strings.NewReplacer(".", "", ",", "").Replace(whole)
	if len(label[2]) == 1 {
		label[2] = "0" + label[2]
	}
	if cents != label[2] {
		return nil
	}
	if cents != "" {
		value += "." + cents
	}
	return price(value, "PEN")
}
