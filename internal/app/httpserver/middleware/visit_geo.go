package middleware

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const unresolvedVisitRegion = "公网（地区未解析）"

type visitGeoEntry struct {
	region  string
	expires time.Time
}

type visitGeoResolver struct {
	mu     sync.Mutex
	cache  map[string]visitGeoEntry
	client *http.Client
	now    func() time.Time
}

func newVisitGeoResolver(client *http.Client) *visitGeoResolver {
	return &visitGeoResolver{cache: make(map[string]visitGeoEntry), client: client, now: time.Now}
}

var visitGeo = newVisitGeoResolver(&http.Client{
	Timeout:       1200 * time.Millisecond,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
})

func visitRegion(raw string) string { return visitGeo.region(raw) }

func (r *visitGeoResolver) region(raw string) string {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return "未知地区"
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return "内网"
	}
	key, now := ip.String(), r.now()
	r.mu.Lock()
	if entry, ok := r.cache[key]; ok && now.Before(entry.expires) {
		r.mu.Unlock()
		return entry.region
	}
	r.mu.Unlock()

	// Independent per-provider deadlines allow the fallback to run even when
	// the first service times out. Only validated IPs enter these fixed URLs.
	region := r.lookup("https://ipwho.is/"+key, key)
	if region == "" {
		region = r.lookup("https://ipapi.co/"+key+"/json/", key)
	}
	ttl := 24 * time.Hour
	if region == "" {
		region, ttl = unresolvedVisitRegion, time.Minute
	}
	r.mu.Lock()
	if len(r.cache) >= 4096 {
		for cachedIP, entry := range r.cache {
			if !now.Before(entry.expires) {
				delete(r.cache, cachedIP)
			}
		}
		if len(r.cache) >= 4096 {
			for cachedIP := range r.cache {
				delete(r.cache, cachedIP)
				break
			}
		}
	}
	r.cache[key] = visitGeoEntry{region: region, expires: r.now().Add(ttl)}
	r.mu.Unlock()
	return region
}

func (r *visitGeoResolver) lookup(endpoint, ip string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "GptPayNow-Visitor/1.0")
	resp, err := r.client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var data struct {
		IP          string `json:"ip"`
		Success     *bool  `json:"success"`
		Error       bool   `json:"error"`
		Country     string `json:"country"`
		CountryName string `json:"country_name"`
		Region      string `json:"region"`
		City        string `json:"city"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&data) != nil || data.Error || (data.Success != nil && !*data.Success) {
		return ""
	}
	if reported := net.ParseIP(data.IP); reported == nil || !reported.Equal(net.ParseIP(ip)) {
		return ""
	}
	country := data.CountryName
	if country == "" && data.Success != nil {
		country = data.Country
	}
	parts := make([]string, 0, 3)
	for _, part := range []string{country, data.Region, data.City} {
		value := strings.TrimSpace(part)
		if value != "" && (len(parts) == 0 || !strings.EqualFold(parts[len(parts)-1], value)) {
			parts = append(parts, value)
		}
	}
	return strings.Join(parts, " · ")
}
