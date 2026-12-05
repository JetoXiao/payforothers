package middleware

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	siteapp "github.com/dujiao-next/internal/modules/site/application"
	sitedomain "github.com/dujiao-next/internal/modules/site/domain"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

// SiteAdminMiddleware is evaluated on every request so revocations are immediate.
// Scoped admins can never fall through to legacy global resource endpoints.
func SiteAdminMiddleware(s *siteapp.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetBool("admin_is_super") {
			c.Next()
			return
		}
		scope, err := s.Store.GetScope(c.GetUint("admin_id"))
		if err != nil {
			response.ErrorWithHTTPStatus(c, 500, response.CodeInternal, "Unable to resolve administrator scope")
			return
		}
		c.Set("site_scope", scope)
		if scope.Restricted {
			p := c.FullPath()
			if strings.TrimSpace(p) == "" {
				p = c.Request.URL.Path
			}
			if strings.HasPrefix(p, "/api/v1/admin/product-catalog") && !scope.AllowsAny("product_catalog") {
				response.ErrorWithHTTPStatus(c, 403, response.CodeForbidden, "Product catalog is not authorized")
				return
			}
			if !(strings.HasPrefix(p, "/api/v1/admin/site-console/") || strings.HasPrefix(p, "/api/v1/admin/product-catalog") || p == "/api/v1/admin/authz/me" || p == "/api/v1/admin/password" || strings.HasPrefix(p, "/api/v1/admin/2fa")) {
				response.ErrorWithHTTPStatus(c, 403, response.CodeForbidden, "Use the authorized site console")
				return
			}
		}
		c.Next()
	}
}

// SiteVisitMiddleware runs after tenant resolution, even on public browsing.
func SiteVisitMiddleware(s *siteapp.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		tenant, ok := resellercontract.TenantFromContext(c.Request.Context())
		// Main-storefront orders use site_id=0. Record their visits too, while
		// keeping payment hosts, unavailable domains and reseller tenants out.
		mainHost := tenant.Host == s.BaseDomain || tenant.Host == "www."+s.BaseDomain
		if !ok || tenant.Unavailable || (tenant.SourceSiteID == 0 && (!tenant.IsMain || !mainHost)) {
			c.Next()
			return
		}
		if key, _ := c.Cookie("gpn_visit"); len(key) != 64 {
			var b [32]byte
			if _, err := rand.Read(b[:]); err == nil {
				c.SetSameSite(http.SameSiteLaxMode)
				c.SetCookie("gpn_visit", hex.EncodeToString(b[:]), 86400*90, "/", "", c.Request.TLS != nil || c.Request.Header.Get("X-Forwarded-Proto") == "https", true)
			}
		}
		c.Next()
		if c.Writer.Status() >= 400 {
			return
		}
		now := time.Now()
		loc, _ := time.LoadLocation("Asia/Shanghai")
		if loc == nil {
			loc = time.FixedZone("Asia/Shanghai", 8*3600)
		}
		clientIP := strings.TrimSpace(c.ClientIP())
		if clientIP == "" {
			clientIP = "unknown"
		}
		bucket := now.Truncate(60 * time.Minute).UTC().Format(time.RFC3339)
		hash := sha256.Sum256([]byte(clientIP + "|" + tenant.Host + "|" + bucket))
		if err := s.Store.RecordVisit(sitedomain.Visit{SiteID: tenant.SourceSiteID, Domain: tenant.Host, Day: now.In(loc).Format("2006-01-02"), VisitorHash: hex.EncodeToString(hash[:]), ClientIP: clientIP, Region: visitRegion(clientIP), UserID: c.GetUint("user_id"), FirstSeenAt: now, LastSeenAt: now}); err != nil {
			ginutil.RequestLog(c).Warnw("site_visit_record_failed", "site_id", tenant.SourceSiteID, "domain", tenant.Host, "error", err)
		}
	}
}
