package handlers

import (
	"context"
	"crypto/md5"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"payment-service/internal/handlers"
	"payment-service/internal/shop"
	"strings"
	"testing"
	"time"

	"common/models"
	"common/robokassa"

	"github.com/gorilla/mux"
)

type fakeShops struct{ shop shop.Shop }

func (f fakeShops) ByAlias(_ context.Context, alias string) (shop.Shop, error) {
	if alias != "demo-vpn-shop" {
		return shop.Shop{}, models.ErrNotFound
	}
	return f.shop, nil
}

type fakeOrders struct {
	order  *models.Order
	marked int
}

func (f *fakeOrders) Get(_ context.Context, id int64) (*models.Order, error) {
	if f.order == nil || f.order.ID != id {
		return nil, models.ErrNotFound
	}
	cp := *f.order
	return &cp, nil
}

func (f *fakeOrders) MarkPaid(_ context.Context, id int64, at time.Time) (bool, error) {
	if f.order.Status == models.OrderPaid {
		return false, nil
	}
	f.order.MarkPaid(at)
	f.marked++
	return true, nil
}

func pendingOrder() *models.Order {
	return &models.Order{ID: 101, MerchantID: 1, AmountMinor: 19900, Status: models.OrderPending, Provider: handlers.ProviderRobokassa}
}

func setup(o *models.Order) (*mux.Router, *fakeOrders) {
	orders := &fakeOrders{order: o}
	shops := fakeShops{shop: shop.Shop{MerchantID: 1, Robokassa: robokassa.Config{Login: "demo", Password1: "pass1", Password2: "pass2"}}}

	router := mux.NewRouter()
	handlers.RegisterRobokassaHandlers(router, shops, orders)

	return router, orders
}

func signed(outSum, inv, password string) url.Values {
	sum := md5.Sum([]byte(outSum + ":" + inv + ":" + password))
	return url.Values{"OutSum": {outSum}, "InvId": {inv}, "SignatureValue": {fmt.Sprintf("%X", sum)}}
}

func get(router *mux.Router, path string, q url.Values) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path+"?"+q.Encode(), nil))
	return rec
}

func TestResultMarksPaidAndIsIdempotent(t *testing.T) {
	router, orders := setup(pendingOrder())
	q := signed("199.000000", "101", "pass2")

	for i := 0; i < 2; i++ { // Robokassa может повторять уведомление
		rec := get(router, "/robokassa/demo-vpn-shop/result", q)
		if rec.Code != http.StatusOK || rec.Body.String() != "OK101" {
			t.Fatalf("attempt %d: %d %q", i, rec.Code, rec.Body.String())
		}
	}

	if orders.marked != 1 || orders.order.Status != models.OrderPaid {
		t.Fatalf("marked=%d status=%s", orders.marked, orders.order.Status)
	}
}

func TestResultAcceptsPost(t *testing.T) {
	router, orders := setup(pendingOrder())

	req := httptest.NewRequest(http.MethodPost, "/robokassa/demo-vpn-shop/result",
		strings.NewReader(signed("199.000000", "101", "pass2").Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Body.String() != "OK101" || orders.marked != 1 {
		t.Fatalf("%d %q marked=%d", rec.Code, rec.Body.String(), orders.marked)
	}
}

func TestResultRejects(t *testing.T) {
	cases := []struct {
		name  string
		order *models.Order
		path  string
		q     url.Values
		code  int
	}{
		{"bad signature", pendingOrder(), "/robokassa/demo-vpn-shop/result", signed("199.000000", "101", "wrong"), 400},
		{"password1 instead of password2", pendingOrder(), "/robokassa/demo-vpn-shop/result", signed("199.000000", "101", "pass1"), 400},
		{"amount mismatch", pendingOrder(), "/robokassa/demo-vpn-shop/result", signed("1.000000", "101", "pass2"), 400},
		{"unknown invoice", pendingOrder(), "/robokassa/demo-vpn-shop/result", signed("199.000000", "999", "pass2"), 404},
		{"unknown shop", pendingOrder(), "/robokassa/other/result", signed("199.000000", "101", "pass2"), 404},
		{"another merchant's invoice", func() *models.Order { o := pendingOrder(); o.MerchantID = 2; return o }(),
			"/robokassa/demo-vpn-shop/result", signed("199.000000", "101", "pass2"), 400},
		{"another provider's invoice", func() *models.Order { o := pendingOrder(); o.Provider = "other"; return o }(),
			"/robokassa/demo-vpn-shop/result", signed("199.000000", "101", "pass2"), 400},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router, orders := setup(tc.order)
			rec := get(router, tc.path, tc.q)

			if rec.Code != tc.code || strings.HasPrefix(rec.Body.String(), "OK") {
				t.Fatalf("code=%d body=%q, want %d without OK", rec.Code, rec.Body.String(), tc.code)
			}
			if orders.marked != 0 {
				t.Fatalf("order must not be marked paid")
			}
		})
	}
}

func TestSuccessDoesNotMarkPaid(t *testing.T) {
	router, orders := setup(pendingOrder())

	rec := get(router, "/robokassa/demo-vpn-shop/success", signed("199.000000", "101", "pass1"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "обрабатывается") {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
	if orders.marked != 0 {
		t.Fatalf("success page must not mark the order paid")
	}

	rec = get(router, "/robokassa/demo-vpn-shop/success", signed("199.000000", "101", "wrong"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("forged success link accepted: %d", rec.Code)
	}
}

func TestFailPage(t *testing.T) {
	router, orders := setup(pendingOrder())

	rec := get(router, "/robokassa/demo-vpn-shop/fail", url.Values{"InvId": {"101"}, "OutSum": {"199.000000"}})
	if rec.Code != http.StatusOK || orders.marked != 0 {
		t.Fatalf("%d marked=%d", rec.Code, orders.marked)
	}
}
