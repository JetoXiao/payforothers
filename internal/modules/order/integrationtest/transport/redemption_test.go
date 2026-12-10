package orderhttp_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	orderhttp "github.com/dujiao-next/internal/modules/order/transport/http"
	procurement "github.com/dujiao-next/internal/modules/procurement/contract"
	"github.com/gin-gonic/gin"
)

type orderQuery struct {
	orderhttp.OrderQuery
	order *orderdomain.Order
}

func (q orderQuery) GetOrderForAdmin(id uint) (*orderdomain.Order, error) {
	if id != q.order.ID {
		return nil, orderhttp.ErrOrderNotFound
	}
	return q.order, nil
}

type redemptionReader func(context.Context, uint) (*procurement.OrderRedemption, error)

func (r redemptionReader) GetRedemptionForLocalOrder(ctx context.Context, id uint) (*procurement.OrderRedemption, error) {
	return r(ctx, id)
}

func TestRedemptionRouteIncludesChildrenAndKeepsPartialFailureDistinct(t *testing.T) {
	gin.SetMode(gin.TestMode)
	query := orderQuery{order: &orderdomain.Order{ID: 1, OrderNo: "PARENT", Children: []orderdomain.Order{
		{ID: 2, OrderNo: "CHILD-2"}, {ID: 3, OrderNo: "CHILD-3"},
	}}}
	var mu sync.Mutex
	var seen []uint
	reader := redemptionReader(func(ctx context.Context, id uint) (*procurement.OrderRedemption, error) {
		mu.Lock()
		seen = append(seen, id)
		mu.Unlock()
		switch id {
		case 1:
			return &procurement.OrderRedemption{Reason: "no_procurement"}, nil
		case 2:
			return &procurement.OrderRedemption{Supported: true, Cards: []procurement.RedemptionCard{{Index: 1, CardHint: "****ABCD", Status: "used"}}}, nil
		default:
			return nil, errors.New("private upstream diagnostics")
		}
	})
	h := orderhttp.NewAdminHandler(query,
		struct{ orderhttp.UserDirectory }{}, struct{ orderhttp.CouponLookup }{},
		struct{ orderhttp.PromotionLookup }{}, struct{ orderhttp.PaymentDirectory }{},
		struct {
			orderhttp.PaymentChannelDirectory
		}{},
	).WithRedemption(reader)
	router := gin.New()
	orderhttp.RegisterAdminRoutes(router.Group("/admin"), h)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/admin/orders/1/redemption?cdk=ARBITRARY", nil))
	body := w.Body.String()
	for _, expected := range []string{`"status_code":0`, `"order_no":"CHILD-2"`, `"status":"used"`, `"order_no":"CHILD-3"`, `"reason":"query_failed"`} {
		if !strings.Contains(body, expected) {
			t.Fatalf("missing %s: %s", expected, body)
		}
	}
	for _, forbidden := range []string{"PARENT", "ARBITRARY", "private upstream diagnostics"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("unexpected data: %s", body)
		}
	}
	if len(seen) != 3 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing children or private cache policy")
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/admin/orders/99/redemption", nil))
	if !strings.Contains(w.Body.String(), `"status_code":404`) || len(seen) != 3 {
		t.Fatal("missing order must not query the partner")
	}
}
