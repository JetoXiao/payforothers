package httpserver

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestConfigureTrustedProxiesRejectsSpoofedForwardedIPFromUntrustedPeer(t *testing.T) {
	engine := gin.New()
	if err := configureTrustedProxies(engine, nil); err != nil {
		t.Fatal(err)
	}
	engine.GET("/ip", func(c *gin.Context) { c.String(http.StatusOK, c.ClientIP()) })

	req := httptest.NewRequest(http.MethodGet, "/ip", nil)
	req.RemoteAddr = "203.0.113.9:1234"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	resp := httptest.NewRecorder()
	engine.ServeHTTP(resp, req)
	if resp.Body.String() != "203.0.113.9" {
		t.Fatalf("untrusted peer spoofed client IP: %q", resp.Body.String())
	}
}

func TestConfigureTrustedProxiesAcceptsForwardedIPFromConfiguredProxy(t *testing.T) {
	engine := gin.New()
	if err := configureTrustedProxies(engine, []string{"127.0.0.1/32"}); err != nil {
		t.Fatal(err)
	}
	engine.GET("/ip", func(c *gin.Context) { c.String(http.StatusOK, c.ClientIP()) })

	req := httptest.NewRequest(http.MethodGet, "/ip", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	resp := httptest.NewRecorder()
	engine.ServeHTTP(resp, req)
	if resp.Body.String() != "1.2.3.4" {
		t.Fatalf("trusted proxy client IP=%q, want 1.2.3.4", resp.Body.String())
	}
}

func TestConfigureTrustedProxiesRejectsInvalidCIDR(t *testing.T) {
	if err := configureTrustedProxies(gin.New(), []string{"not-a-cidr"}); err == nil {
		t.Fatal("expected invalid trusted proxy configuration to fail")
	}
}

func TestConfigureTrustedProxiesRejectsTrustAllNetworks(t *testing.T) {
	for _, network := range []string{"0.0.0.0/0", "::/0"} {
		t.Run(network, func(t *testing.T) {
			if err := configureTrustedProxies(gin.New(), []string{network}); err == nil {
				t.Fatalf("expected %s to be rejected", network)
			}
		})
	}
}

func TestDockerGatewayClientIP(t *testing.T) {
	for _, tc := range []struct {
		name, peer, forwarded, realIP, cloudflare, want string
	}{
		{"nginx_ipv4", "172.19.0.1:1234", "198.51.100.20", "198.51.100.20", "", "198.51.100.20"},
		{"nginx_ipv6", "172.19.0.1:1234", "2001:db8::20", "2001:db8::20", "", "2001:db8::20"},
		{"spoofed_leftmost", "172.19.0.1:1234", "1.2.3.4, 198.51.100.20", "198.51.100.20", "1.2.3.4", "198.51.100.20"},
		{"real_ip_fallback", "172.19.0.1:1234", "invalid", "198.51.100.20", "", "198.51.100.20"},
		{"public_peer", "198.51.100.20:1234", "1.2.3.4", "1.2.3.4", "1.2.3.4", "198.51.100.20"},
		{"other_docker_peer", "172.19.0.99:1234", "1.2.3.4", "1.2.3.4", "", "172.19.0.99"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := gin.New()
			if err := configureTrustedProxies(engine, []string{"127.0.0.1/32", "::1/128", "172.19.0.1/32"}); err != nil {
				t.Fatal(err)
			}
			engine.GET("/ip", func(c *gin.Context) { c.String(http.StatusOK, c.ClientIP()) })
			req := httptest.NewRequest(http.MethodGet, "/ip", nil)
			req.RemoteAddr = tc.peer
			req.Header.Set("X-Forwarded-For", tc.forwarded)
			req.Header.Set("X-Real-IP", tc.realIP)
			req.Header.Set("CF-Connecting-IP", tc.cloudflare)
			resp := httptest.NewRecorder()
			engine.ServeHTTP(resp, req)
			if resp.Body.String() != tc.want {
				t.Fatalf("client IP = %q, want %q", resp.Body.String(), tc.want)
			}
		})
	}
}
