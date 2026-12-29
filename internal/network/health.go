package network

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// TemplateHealth is a one-off production gate, never a stored reading. Reuse
// the public-only dialer with no proxy, redirects, cookies or decompression.
func TemplateHealth(ctx context.Context, target string) bool {
	canonical, err := Endpoint(target)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, canonical, nil)
	if err != nil || req.URL.Scheme != "https" {
		return false
	}
	client := http.Transport{DialContext: public.dialPublic, DisableKeepAlives: true, DisableCompression: true}
	res, err := client.RoundTrip(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 257))
	var v map[string]any
	return err == nil && res.StatusCode == 200 && len(data) <= 256 && json.Unmarshal(data, &v) == nil && len(v) == 1 && v["ok"] == true
}
