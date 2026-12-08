package searchhtml

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/dujiao-next/internal/app/container"
	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/htmltext"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"
	producthttp "github.com/dujiao-next/internal/modules/catalog/product/transport/http"
	productview "github.com/dujiao-next/internal/modules/catalog/product/transport/presenter"
	contentcontract "github.com/dujiao-next/internal/modules/content/contract"
	contentdomain "github.com/dujiao-next/internal/modules/content/domain"
	reseller "github.com/dujiao-next/internal/modules/reseller/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/web"
	"github.com/gin-gonic/gin"
)

const searchHomeTitle = "ChatGPT Plus/Pro 订阅充值、Codex 额度充值、Gemini 会员 - GptPayNow"
const searchHomeDescription = "GptPayNow 提供 ChatGPT Plus、Pro 订阅充值，Codex 250点/500点额度充值及 Gemini Plus、Pro、Ultra 会员。查看实时价格、账号要求与兑换说明，支持在线下单、自动卡密交付和订单查询。"

type searchHTML struct {
	origin     string
	products   func(string, string, int, int) ([]productview.Product, int64, error)
	categories func() ([]categorydomain.Category, error)
	post       func(context.Context, string) (*contentdomain.Post, error)
}

func NewRenderer(c *container.Container, cfg *config.Config, products *producthttp.PublicHandler) web.IndexRenderer {
	origin := "https://www.gptpaynow.com"
	if base := strings.TrimSpace(cfg.Reseller.SubdomainBase); base != "" {
		origin = "https://www." + strings.TrimPrefix(base, "www.")
	}
	if brand, err := c.SettingService.GetSiteBrand(); err == nil && validSearchOrigin(brand.SiteURL) != "" {
		origin = validSearchOrigin(brand.SiteURL)
	}
	if validSearchOrigin(origin) == "" {
		origin = "https://www.gptpaynow.com"
	}
	s := &searchHTML{origin: origin, products: products.SearchProducts, categories: c.CategoryService.ListActive, post: c.ContentPostService.GetPublicBySlug}
	return s.render
}

func validSearchOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func searchText(raw interface{}) string {
	if s, ok := raw.(string); ok {
		return htmltext.StripToPlainText(s)
	}
	var m map[string]interface{}
	switch value := raw.(type) {
	case map[string]interface{}:
		m = value
	case jsonmap.JSON:
		m = map[string]interface{}(value)
	}
	for _, lang := range []string{"zh-CN", "en-US", "zh-TW"} {
		if s, ok := m[lang].(string); ok && strings.TrimSpace(s) != "" {
			return htmltext.StripToPlainText(s)
		}
	}
	return ""
}

func shortSearchText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > 180 {
		return string(r[:179]) + "…"
	}
	return s
}

func (s *searchHTML) render(c *gin.Context, index []byte) ([]byte, int) {
	path := c.Request.URL.Path
	p := web.SEOPage{Title: "GptPayNow", Canonical: s.origin + path, Image: s.origin + "/gptpaynow.png"}
	// Preserve existing tenant UI and never expose main pricing on reseller HTML.
	if reseller.NormalizeHost(c.Request.Host) != reseller.NormalizeHost(strings.TrimPrefix(s.origin, "https://")) {
		p.NoIndex = true
		c.Header("X-Robots-Tag", "noindex, follow")
		return web.RenderSEO(index, p)
	}
	if path != "/" && strings.HasSuffix(path, "/") {
		c.Redirect(http.StatusMovedPermanently, strings.TrimRight(path, "/")+querySuffix(c.Request.URL.RawQuery))
		return nil, http.StatusMovedPermanently
	}
	data := searchPage{Title: "GptPayNow", Description: searchHomeDescription}
	page := 1
	if raw := c.Query("page"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 1000 {
			return s.missing(c, index)
		}
		page = v
		if page > 1 {
			p.Canonical += "?page=" + strconv.Itoa(page)
		}
	}
	var err error
	switch {
	case path == "/" || path == "/products" || strings.HasPrefix(path, "/categories/"):
		categoryID := ""
		data.Categories, err = s.categories()
		if err != nil {
			break
		}
		p.Title = searchHomeTitle
		data.Title = "ChatGPT、Codex 与 Gemini 订阅及额度充值"
		if strings.HasPrefix(path, "/categories/") {
			slug := strings.TrimPrefix(path, "/categories/")
			found := false
			for _, category := range data.Categories {
				if category.Slug == slug {
					found = true
					categoryID = strconv.FormatUint(uint64(category.ID), 10)
					name := searchText(category.NameJSON)
					data.Title = name + " 订阅充值与商品价格"
					p.Title = data.Title + " - GptPayNow"
					data.Description = "查看 " + name + " 相关商品、套餐价格、账号要求、卡密交付与兑换说明。购买前请核对商品规格与适用条件。"
				}
			}
			if !found {
				return s.missing(c, index)
			}
		}
		var total int64
		data.Products, total, err = s.products(categoryID, "", page, 100)
		if err == nil && page > 1 && len(data.Products) == 0 {
			return s.missing(c, index)
		}
		if total > int64(page*100) {
			data.Next = path + "?page=" + strconv.Itoa(page+1)
		}
		if page > 1 {
			p.Title += "（第 " + strconv.Itoa(page) + " 页）"
		}
		p.Schemas = []any{map[string]any{"@context": "https://schema.org", "@type": "WebSite", "name": "GptPayNow", "url": s.origin + "/", "description": searchHomeDescription}}
	case strings.HasPrefix(path, "/products/"):
		var products []productview.Product
		products, _, err = s.products("", strings.TrimPrefix(path, "/products/"), 1, 1)
		if errors.Is(err, productcontract.ErrNotFound) || (err == nil && len(products) == 0) {
			return s.missing(c, index)
		}
		if err != nil {
			break
		}
		product := products[0]
		data.Product = &product
		data.Title = searchText(product.Title)
		data.Description = searchText(product.SeoMeta["description"])
		if data.Description == "" {
			data.Description = searchText(product.Description)
		}
		data.Body = searchText(product.Content)
		if len([]rune(data.Body)) > 18000 {
			data.Body = string([]rune(data.Body)[:18000])
		}
		p.Title = data.Title + " - GptPayNow"
		if len(product.Images) > 0 {
			p.Image = searchImage(s.origin, product.Images[0])
		}
		p.Schemas = []any{s.productSchema(product, p.Canonical, p.Image), map[string]any{"@context": "https://schema.org", "@type": "BreadcrumbList", "itemListElement": []any{
			map[string]any{"@type": "ListItem", "position": 1, "name": "首页", "item": s.origin + "/"},
			map[string]any{"@type": "ListItem", "position": 2, "name": data.Title, "item": p.Canonical},
		}}}
	case path == "/tutorials/chatgpt-recharge":
		data.Title = "ChatGPT 充值与卡密兑换教程"
		data.Description = "了解 ChatGPT Plus、Pro 充值前的账号条件、卡密交付和兑换步骤，以及到账核对与常见问题。"
		data.Body = "购买前请阅读对应商品的账号条件，核对地区、订阅状态和充值规格。支付后在订单详情查看卡密，再按兑换服务的当前指引操作。卡密交付与订阅到账是不同步骤，完成后请在本人账号订阅页面核对权益。不要向客服发送密码或登录凭据；遇到问题请保留订单号与脱敏截图。"
		p.Title = data.Title + " - GptPayNow"
	case path == "/downloads":
		data.Title = "AI 工具资源下载"
		data.Description = "GptPayNow 资源下载中心：查看已发布的 AI 工具和安装包，按页面说明选择文件并下载。"
		p.Title = data.Title + " - GptPayNow"
	case strings.HasPrefix(path, "/blog/"):
		var post *contentdomain.Post
		post, err = s.post(c.Request.Context(), strings.TrimPrefix(path, "/blog/"))
		if errors.Is(err, contentcontract.ErrNotFound) || (err == nil && post == nil) {
			return s.missing(c, index)
		}
		if err != nil {
			break
		}
		data.Title = searchText(post.TitleJSON)
		data.Description = searchText(post.SummaryJSON)
		data.Body = searchText(post.ContentJSON)
		p.Title = data.Title + " - GptPayNow"
	case path == "/blog" || path == "/notice" || path == "/about" || path == "/privacy" || path == "/terms":
		names := map[string]string{"/blog": "文章与使用指南", "/notice": "网站公告", "/about": "关于 GptPayNow", "/privacy": "隐私政策", "/terms": "服务条款"}
		data.Title = names[path]
		data.Description = "查看 GptPayNow 的" + names[path] + "。"
		p.Title = data.Title + " - GptPayNow"
	default:
		private := false
		for _, prefix := range []string{"/me", "/cart", "/checkout", "/pay", "/orders", "/recharge-orders", "/guest", "/auth", "/login", "/register", "/forgot-password", "/reset-password", "/reseller"} {
			if path == prefix || strings.HasPrefix(path, prefix+"/") {
				private = true
				break
			}
		}
		if !private {
			return s.missing(c, index)
		}
		p.NoIndex = true
		p.Title = "账户与订单 - GptPayNow"
		data.Title = "账户与订单"
	}
	if err != nil {
		p.Status = http.StatusServiceUnavailable
		p.NoIndex = true
		p.Title = "页面暂时不可用 - GptPayNow"
		c.Header("Retry-After", "60")
		data = searchPage{Title: "页面暂时不可用", Description: "请稍后重试。"}
	}
	p.Description = shortSearchText(data.Description)
	var body strings.Builder
	if err := searchTemplate.Execute(&body, data); err == nil {
		p.Content = template.HTML(body.String())
	}
	if p.NoIndex || p.Status >= 400 {
		c.Header("X-Robots-Tag", "noindex, follow")
	}
	return web.RenderSEO(index, p)
}

func (s *searchHTML) missing(c *gin.Context, index []byte) ([]byte, int) {
	c.Header("X-Robots-Tag", "noindex, follow")
	return web.RenderSEO(index, web.SEOPage{Title: "页面未找到 - GptPayNow", NoIndex: true, Status: 404, Content: template.HTML(`<h1>页面未找到</h1><p>商品可能已下架或链接已失效，请返回首页查看当前商品。</p>`)})
}

func querySuffix(raw string) string {
	if raw != "" {
		return "?" + raw
	}
	return ""
}
func searchImage(origin, raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if u.IsAbs() {
		if u.Scheme == "https" {
			return u.String()
		}
		return ""
	}
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		return origin + raw
	}
	return ""
}

func (s *searchHTML) productSchema(p productview.Product, canonical, image string) map[string]any {
	offers := []any{}
	for _, sku := range p.SKUs {
		if !sku.IsActive {
			continue
		}
		price := sku.PriceAmount.String()
		if sku.PromotionPriceAmount != nil {
			price = sku.PromotionPriceAmount.String()
		}
		availability := "https://schema.org/InStock"
		if sku.IsSoldOut {
			availability = "https://schema.org/OutOfStock"
		}
		offers = append(offers, map[string]any{"@type": "Offer", "name": searchText(sku.SpecValues), "sku": sku.SKUCode, "price": price, "priceCurrency": "CNY", "availability": availability, "url": canonical, "seller": map[string]string{"@type": "Organization", "name": "GptPayNow"}})
	}
	return map[string]any{"@context": "https://schema.org", "@type": "Product", "name": searchText(p.Title), "description": shortSearchText(searchText(p.Description)), "image": image, "url": canonical, "sku": fmt.Sprint(p.ID), "offers": offers}
}

type searchPage struct {
	Title, Description, Body, Next string
	Categories                     []categorydomain.Category
	Products                       []productview.Product
	Product                        *productview.Product
}

var searchTemplate = template.Must(template.New("search").Funcs(template.FuncMap{"text": searchText}).Parse(`
<h1>{{.Title}}</h1><p>{{.Description}}</p>
{{if .Categories}}<section><h2>商品分类</h2><ul>{{range .Categories}}<li><a href="/categories/{{.Slug}}">{{text .NameJSON}}</a></li>{{end}}</ul></section>{{end}}
{{if .Products}}<section><h2>套餐、规格与价格</h2>{{range .Products}}<article><h3><a href="/products/{{.Slug}}">{{text .Title}}</a></h3><p>{{text .Description}}</p><p>价格：{{.PriceAmount}} CNY</p>{{if .Images}}<img src="{{index .Images 0}}" alt="{{text .Title}}" width="240" height="240" loading="lazy">{{end}}</article>{{end}}</section>{{end}}
{{if .Product}}<section>{{if .Product.Images}}<img src="{{index .Product.Images 0}}" alt="{{.Title}}" width="360" height="360">{{end}}<h2>选择规格</h2><table><thead><tr><th>规格</th><th>价格</th><th>库存状态</th></tr></thead><tbody>{{range .Product.SKUs}}{{if .IsActive}}<tr><td>{{text .SpecValues}}</td><td>{{.PriceAmount}} CNY</td><td>{{if .IsSoldOut}}暂时缺货{{else}}可购买{{end}}</td></tr>{{end}}{{end}}</tbody></table></section>{{end}}
{{if .Body}}<section><h2>详细说明</h2><div style="white-space:pre-line">{{.Body}}</div></section>{{end}}
{{if .Next}}<a href="{{.Next}}">下一页商品</a>{{end}}
<section><h2>购买与使用说明</h2><p>购买前核对账号要求、商品规格和交付方式。卡密交付与订阅或额度到账是不同步骤，以商品说明、订单状态和本人账号实际权益为准。</p><p><a href="/tutorials/chatgpt-recharge">充值与兑换教程</a> · <a href="/privacy">隐私政策</a> · <a href="/terms">服务条款</a></p></section>`))
