package linkpreview

import (
	"bytes"
	"context"
	"errors"
	"golang.org/x/net/html/charset"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func Fetch(ctx context.Context, raw string) (Metadata, error) {
	if !ValidURL(raw) {
		return Metadata{}, errors.New("Usa un enlace HTTPS público de la tienda.")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	raw = NormalizeURL(raw)
	client := Client()
	client.Transport = &politeTransport{base: client.Transport, scheduler: sharedSources}
	defer client.CloseIdleConnections()
	return fetchWithClient(ctx, raw, client)
}
func fetchWithClient(ctx context.Context, raw string, client *http.Client) (Metadata, error) {
	page, _ := url.Parse(raw)
	// Prefer a supported public product API before requesting the heavier HTML page.
	primary := shopifyStorefront(ctx, client, page)
	primary.URL = raw
	if primary.Title != "" && primary.ImageURL != "" && primary.Description != "" && primary.Price != nil && primary.Availability != "unknown" {
		return primary, nil
	}
	req := previewRequest(ctx, raw)
	res, err := client.Do(req)
	if err != nil {
		if primary.Title != "" {
			return primary, nil
		}
		var limited *SourceRateLimit
		if errors.As(err, &limited) {
			return Metadata{}, limited
		}
		return Metadata{}, errors.New("La tienda no comparte una vista previa. Completa los datos manualmente.")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Type"), "text/html") {
		if primary.Title != "" {
			return primary, nil
		}
		return Metadata{}, errors.New("No pudimos leer el artículo. Puedes completar sus datos.")
	}
	body, err := readHTML(res)
	if err != nil && len(body) == 0 {
		return Metadata{}, errors.New("No pudimos leer la ficha del producto.")
	}
	data := Parse(bytes.NewReader(body), res.Request.URL.String())
	if mercadoHost(page.Hostname()) && sameProductURL(res.Request.URL.String(), raw) {
		completeMercadoPrice(ctx, client, &data)
	}
	if data.ImageURL == "" || !usefulTitle(data.Title, raw) || data.Price == nil || data.Availability == "unknown" {
		if extra := vtexStorefront(ctx, client, res.Request.URL, body); extra.Title != "" {
			data = mergeMetadata(data, extra)
		}
	}
	if primary.Title != "" {
		data = mergeMetadata(data, primary)
	}
	data.URL = raw
	if !usefulTitle(data.Title, raw) {
		return Metadata{}, errors.New("La tienda no compartió la ficha de este producto. Conserva el enlace y completa su nombre e imagen.")
	}
	return data, nil
}

func readHTML(res *http.Response) ([]byte, error) {
	// Read bounded HTML, including product JSON-LD placed after the head.
	reader, err := charset.NewReader(io.LimitReader(res.Body, 4<<20), res.Header.Get("Content-Type"))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(reader, 4<<20))
}

func productRequest(ctx context.Context, raw string) *http.Request {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	req.Header.Set("User-Agent", "Vitruko/1.0 (+https://vitruko.lat; product preview)")
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Accept-Language", "es-PE,es;q=0.9,en;q=0.7")
	return req
}

func previewRequest(ctx context.Context, raw string) *http.Request {
	req := productRequest(ctx, raw)
	// Mercado Libre serves product Open Graph through its share-preview profile.
	// Keep Vitruko identified; no account cookies or private API are involved.
	if mercadoHost(req.URL.Hostname()) {
		req.Header.Set("User-Agent", "WhatsApp/2.24.7.81 Vitruko/1.0 (+https://vitruko.lat; product link preview)")
	}
	return req
}
