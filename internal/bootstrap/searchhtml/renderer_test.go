package searchhtml

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"
	productview "github.com/dujiao-next/internal/modules/catalog/product/transport/presenter"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

func sampleSearch(t *testing.T) *searchHTML {
	t.Helper()
	p := productview.Product{ID: 24, Slug: "codex-credits", Title: jsonmap.JSON{"zh-CN": "Codex 额度充值"}, Description: jsonmap.JSON{"zh-CN": "250 点 / 500 点"}, Content: jsonmap.JSON{"zh-CN": "<p>充值说明</p><script>alert(1)</script>"}, Images: []string{"/uploads/codex.webp"}, SKUs: []productview.SKU{
		{ID: 24, SKUCode: "250", SpecValues: jsonmap.JSON{"zh-CN": "250点"}, PriceAmount: money.FromDecimal(decimal.NewFromInt(88)), IsActive: true},
		{ID: 25, SKUCode: "500", SpecValues: jsonmap.JSON{"zh-CN": "500点"}, PriceAmount: money.FromDecimal(decimal.NewFromInt(168)), IsActive: true, IsSoldOut: true},
	}}
	return &searchHTML{origin: "https://www.example.com", products: func(category, slug string, page, limit int) ([]productview.Product, int64, error) {
		if slug != "" && slug != "codex-credits" {
			return nil, 0, productcontract.ErrNotFound
		}
		if page > 1 {
			return nil, 1, nil
		}
		return []productview.Product{p}, 1, nil
	}, categories: func() ([]categorydomain.Category, error) {
		return []categorydomain.Category{{ID: 2, Slug: "gemini", NameJSON: jsonmap.JSON{"zh-CN": "Gemini"}, IsActive: true}}, nil
	}}
}

func renderSearchTest(t *testing.T, s *searchHTML, path, host string) (string, int, *httptest.ResponseRecorder) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "https://"+host+path, nil)
	body, status := s.render(c, []byte(`<html><head><title>home</title><link rel="canonical" href="https://www.example.com/"></head><body><div id="app"></div><script type="module" src="/assets/app.js"></script></body></html>`))
	return string(body), status, w
}

func TestSearchHTMLProductContainsBothRealOffers(t *testing.T) {
	body, status, _ := renderSearchTest(t, sampleSearch(t), "/products/codex-credits?from=ad", "www.example.com")
	if status != 200 {
		t.Fatal(status)
	}
	for _, part := range []string{`<h1>Codex 额度充值</h1>`, `https://www.example.com/products/codex-credits`, `"price":"88.00"`, `"price":"168.00"`, `https://schema.org/OutOfStock`, `充值说明`} {
		if !strings.Contains(body, part) {
			t.Fatalf("missing %s", part)
		}
	}
	if strings.Contains(body, `<script>alert(1)</script>`) || strings.Contains(body, `?from=ad`) {
		t.Fatal("unsafe or noncanonical content")
	}
}

func TestSearchHTMLCategoryAndLinks(t *testing.T) {
	body, status, _ := renderSearchTest(t, sampleSearch(t), "/categories/gemini", "www.example.com")
	if status != 200 || !strings.Contains(body, "Gemini 订阅充值与商品价格") || !strings.Contains(body, `href="/products/codex-credits"`) {
		t.Fatal(body)
	}
}

func TestSearchHTMLMissingAndPrivate(t *testing.T) {
	for _, path := range []string{"/products/missing", "/categories/missing", "/not-a-route", "/products?page=2"} {
		body, status, _ := renderSearchTest(t, sampleSearch(t), path, "www.example.com")
		if status != 404 || !strings.Contains(body, "noindex") {
			t.Fatalf("%s %d %s", path, status, body)
		}
	}
	body, status, w := renderSearchTest(t, sampleSearch(t), "/me/orders", "www.example.com")
	if status != 200 || !strings.Contains(w.Header().Get("X-Robots-Tag"), "noindex") || strings.Contains(body, `"@type":"Product"`) {
		t.Fatal(body)
	}
}

func TestSearchHTMLSubsiteDoesNotLeakMainProductData(t *testing.T) {
	s := sampleSearch(t)
	s.products = func(string, string, int, int) ([]productview.Product, int64, error) {
		t.Fatal("subsite queried main products")
		return nil, 0, nil
	}
	body, status, w := renderSearchTest(t, s, "/products/codex-credits", "shop.example.com")
	if status != 200 || !strings.Contains(w.Header().Get("X-Robots-Tag"), "noindex") || strings.Contains(body, "88.00") {
		t.Fatal(body)
	}
}

func TestSearchHTMLQueryFailureReturns503(t *testing.T) {
	s := sampleSearch(t)
	s.categories = func() ([]categorydomain.Category, error) { return nil, errors.New("database unavailable") }
	body, status, w := renderSearchTest(t, s, "/", "www.example.com")
	if status != 503 || w.Header().Get("Retry-After") == "" || !strings.Contains(body, "noindex") {
		t.Fatal(body)
	}
}

func TestSearchHTMLTrailingSlashRedirect(t *testing.T) {
	_, status, w := renderSearchTest(t, sampleSearch(t), "/products/codex-credits/?x=1", "www.example.com")
	if status != 301 || w.Header().Get("Location") != "/products/codex-credits?x=1" {
		t.Fatal(w.Header())
	}
}
