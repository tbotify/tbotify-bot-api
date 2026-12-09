package handlers

import (
	"context"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"payment-service/internal/shop"
	"strconv"
	"time"

	"common/models"
	"common/network"

	"github.com/gorilla/mux"
)

const (
	ProviderRobokassa = "robokassa"
)

type Shops interface {
	ByAlias(ctx context.Context, alias string) (shop.Shop, error)
}

type Orders interface {
	Get(ctx context.Context, id int64) (*models.Order, error)
	MarkPaid(ctx context.Context, id int64, at time.Time) (changed bool, err error)
}

type RobokassaHandlers struct {
	shops  Shops
	orders Orders
}

func RegisterRobokassaHandlers(router *mux.Router, shops Shops, orders Orders) *RobokassaHandlers {
	h := &RobokassaHandlers{shops: shops, orders: orders}

	rk := router.PathPrefix("/robokassa/{alias:[A-Za-z0-9_-]{1,128}}").Subrouter()
	rk.HandleFunc("/result", h.result).Methods(http.MethodGet, http.MethodPost)
	rk.HandleFunc("/success", h.success).Methods(http.MethodGet, http.MethodPost)
	rk.HandleFunc("/fail", h.fail).Methods(http.MethodGet, http.MethodPost)

	return h
}

func (h *RobokassaHandlers) result(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	alias := mux.Vars(r)["alias"]

	if err := r.ParseForm(); err != nil {
		network.RespondPlain(w, http.StatusBadRequest, "bad request")
		return
	}

	shop, ok := h.shop(w, r, alias)
	if !ok {
		return
	}

	n, err := shop.Robokassa.VerifyResult(r.Form)
	if err != nil {
		slog.WarnContext(ctx, "robokassa: result rejected", "alias", alias, "err", err)
		network.RespondPlain(w, http.StatusBadRequest, "bad request")
		return
	}

	order, err := h.orders.Get(ctx, n.InvID)
	switch {
	case errors.Is(err, models.ErrNotFound):
		slog.WarnContext(ctx, "robokassa: unknown invoice", "alias", alias, "inv_id", n.InvID)
		network.RespondPlain(w, http.StatusNotFound, "unknown invoice")
		return
	case err != nil:
		slog.ErrorContext(ctx, "robokassa: load order", "inv_id", n.InvID, "err", err)
		network.RespondPlain(w, http.StatusInternalServerError, "internal error")
		return
	}

	if order.MerchantID != shop.MerchantID || order.Provider != ProviderRobokassa {
		slog.ErrorContext(ctx, "robokassa: invoice belongs to another merchant or provider",
			"alias", alias, "inv_id", order.ID, "provider", order.Provider)
		network.RespondPlain(w, http.StatusBadRequest, "bad request")
		return
	}

	if order.AmountMinor != n.AmountMinor {
		slog.ErrorContext(ctx, "robokassa: amount mismatch",
			"inv_id", order.ID, "expected_minor", order.AmountMinor, "got_minor", n.AmountMinor)
		network.RespondPlain(w, http.StatusBadRequest, "bad request")
		return
	}

	changed, err := h.orders.MarkPaid(ctx, order.ID, time.Now())
	if err != nil {
		slog.ErrorContext(ctx, "robokassa: mark paid", "inv_id", order.ID, "err", err)
		network.RespondPlain(w, http.StatusInternalServerError, "internal error")
		return
	}

	if changed {
		slog.InfoContext(ctx, "robokassa: order paid", "inv_id", order.ID, "amount_minor", n.AmountMinor)
		if order.Status != models.OrderPending {
			slog.WarnContext(ctx, "robokassa: order was paid after it left PENDING",
				"inv_id", order.ID, "previous_status", order.Status)
		}
	}

	network.RespondPlain(w, http.StatusOK, "OK"+strconv.FormatInt(order.ID, 10))
}

func (h *RobokassaHandlers) success(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	alias := mux.Vars(r)["alias"]

	if err := r.ParseForm(); err != nil {
		respondPage(w, http.StatusBadRequest, "Некорректная ссылка", "Вернитесь в Telegram.")
		return
	}

	shop, ok := h.shop(w, r, alias)
	if !ok {
		return
	}

	n, err := shop.Robokassa.VerifyRedirect(r.Form)
	if err != nil {
		slog.WarnContext(ctx, "robokassa: success redirect rejected", "alias", alias, "err", err)
		respondPage(w, http.StatusBadRequest, "Некорректная ссылка", "Вернитесь в Telegram.")
		return
	}

	if shop.ReturnURL != "" {
		http.Redirect(w, r, shop.ReturnURL, http.StatusSeeOther)
		return
	}

	order, err := h.orders.Get(ctx, n.InvID)
	if err == nil && order.MerchantID == shop.MerchantID && order.Status == models.OrderPaid {
		respondPage(w, http.StatusOK, "Оплата получена", "Спасибо! Вернитесь в Telegram.")
		return
	}

	respondPage(w, http.StatusOK, "Платёж обрабатывается", "Это займёт несколько секунд. Вернитесь в Telegram и проверьте заказ.")
}

func (h *RobokassaHandlers) fail(w http.ResponseWriter, r *http.Request) {
	shop, ok := h.shop(w, r, mux.Vars(r)["alias"])
	if !ok {
		return
	}

	if shop.ReturnURL != "" {
		http.Redirect(w, r, shop.ReturnURL, http.StatusSeeOther)
		return
	}

	respondPage(w, http.StatusOK, "Оплата не завершена", "Вернитесь в Telegram и повторите попытку.")
}

func (h *RobokassaHandlers) shop(w http.ResponseWriter, r *http.Request, alias string) (shop.Shop, bool) {
	sh, err := h.shops.ByAlias(r.Context(), alias)

	switch {
	case err == nil:
		return sh, true
	case errors.Is(err, models.ErrNotFound):
		network.RespondPlain(w, http.StatusNotFound, "unknown shop")
	default:
		slog.ErrorContext(r.Context(), "robokassa: load shop", "alias", alias, "err", err)
		network.RespondPlain(w, http.StatusInternalServerError, "internal error")
	}

	return shop.Shop{}, false
}

var pageTmpl = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Title}}</title>
<body style="font-family:system-ui,sans-serif;max-width:480px;margin:48px auto;padding:0 16px">
<h2>{{.Title}}</h2><p>{{.Text}}</p></body></html>`))

func respondPage(w http.ResponseWriter, code int, title, text string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	_ = pageTmpl.Execute(w, struct{ Title, Text string }{title, text})
}
