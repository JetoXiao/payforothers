package middleware

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type visitGeoRoundTripper func(*http.Request) (*http.Response, error)

func (f visitGeoRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func geoResponse(body string, code int) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func TestVisitGeoPrivateAndInvalidSkipLookup(t *testing.T) {
	r := newVisitGeoResolver(&http.Client{Transport: visitGeoRoundTripper(func(*http.Request) (*http.Response, error) {
		t.Fatal("non-public IP sent to external lookup")
		return nil, nil
	})})
	for _, ip := range []string{"172.19.0.1", "127.0.0.1", "::1", "::", "0.0.0.0", "fc00::1", "224.0.0.1"} {
		if got := r.region(ip); got != "内网" {
			t.Errorf("%s: %s", ip, got)
		}
	}
	if got := r.region("invalid"); got != "未知地区" {
		t.Fatal(got)
	}
}

func TestVisitGeoPrimarySuccessAndCache(t *testing.T) {
	calls := 0
	r := newVisitGeoResolver(&http.Client{Transport: visitGeoRoundTripper(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host != "ipwho.is" || req.URL.Path != "/2001:4860:4860::8888" {
			t.Fatalf("unexpected lookup: %s", req.URL)
		}
		return geoResponse(`{"ip":"2001:4860:4860::8888","success":true,"country":"United States","region":"California","city":"Mountain View"}`, 200), nil
	})})
	want := "United States · California · Mountain View"
	for i := 0; i < 2; i++ {
		if got := r.region("2001:4860:4860::8888"); got != want {
			t.Fatalf("got %s", got)
		}
	}
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestVisitGeoFallback(t *testing.T) {
	for _, bad := range []string{"network_error", "rate_limit", "invalid_json", "provider_error", "wrong_ip"} {
		t.Run(bad, func(t *testing.T) {
			calls := 0
			r := newVisitGeoResolver(&http.Client{Transport: visitGeoRoundTripper(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Host == "ipwho.is" {
					switch bad {
					case "network_error":
						return nil, errors.New("unavailable")
					case "rate_limit":
						return geoResponse(`{}`, 429), nil
					case "invalid_json":
						return geoResponse(`<html>error</html>`, 200), nil
					case "provider_error":
						return geoResponse(`{"ip":"8.8.8.8","success":false}`, 200), nil
					default:
						return geoResponse(`{"ip":"1.1.1.1","success":true,"country":"Australia"}`, 200), nil
					}
				}
				if req.Context().Err() != nil {
					t.Fatal("fallback inherited failed context")
				}
				return geoResponse(`{"ip":"8.8.8.8","country_name":"United States","region":"California","city":"Mountain View"}`, 200), nil
			})})
			if got := r.region("8.8.8.8"); got != "United States · California · Mountain View" {
				t.Fatal(got)
			}
			if calls != 2 {
				t.Fatal(calls)
			}
		})
	}
}

func TestVisitGeoFailureRetriesSoon(t *testing.T) {
	now, calls, available := time.Now(), 0, false
	r := newVisitGeoResolver(&http.Client{Transport: visitGeoRoundTripper(func(*http.Request) (*http.Response, error) {
		calls++
		if available {
			return geoResponse(`{"ip":"8.8.8.8","success":true,"country":"United States"}`, 200), nil
		}
		return geoResponse(`{}`, 503), nil
	})})
	r.now = func() time.Time { return now }
	if r.region("8.8.8.8") != unresolvedVisitRegion || r.region("8.8.8.8") != unresolvedVisitRegion || calls != 2 {
		t.Fatal("failed lookup not cached briefly")
	}
	now, available = now.Add(61*time.Second), true
	if r.region("8.8.8.8") != "United States" || calls != 3 {
		t.Fatal("failed lookup cached too long")
	}
}
