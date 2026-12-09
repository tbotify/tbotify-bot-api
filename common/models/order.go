package models

import "time"

type OrderStatus string

const (
	OrderPending   OrderStatus = "PENDING"
	OrderPaid      OrderStatus = "PAID"
	OrderCancelled OrderStatus = "CANCELLED"
	OrderExpired   OrderStatus = "EXPIRED"
)

type OrderAttribute struct {
	ID    string `json:"id" database:"id"`
	Name  string `json:"name" database:"name"`
	Value string `json:"value" database:"value"`
}

type Order struct {
	ID             int64            `json:"id" database:"id"`
	MerchantID     int64            `json:"merchant_id" database:"merchant_id"`
	TelegramID     int64            `json:"telegram_id" database:"telegram_id"`
	ItemID         string           `json:"item_id" database:"item_id"`
	ItemTitle      string           `json:"item_title" database:"item_title"`
	AmountMinor    int64            `json:"amount_minor" database:"amount_minor"`
	Currency       string           `json:"currency" database:"currency"`
	Attributes     []OrderAttribute `json:"attributes" database:"attributes"`
	Status         OrderStatus      `json:"status" database:"status"`
	Provider       string           `json:"provider" database:"provider"`
	IdempotencyKey string           `json:"idempotency_key" database:"idempotency_key"`
	ExpiresAt      time.Time        `json:"expires_at" database:"expires_at"`
	PaidAt         *time.Time       `json:"paid_at" database:"paid_at"`
	CreatedAt      time.Time        `json:"created_at" database:"created_at"`
	UpdatedAt      time.Time        `json:"updated_at" database:"updated_at"`
}

func (o *Order) MarkPaid(now time.Time) (changed bool) {
	if o.Status == OrderPaid {
		return false
	}
	o.Status, o.PaidAt = OrderPaid, &now
	return true
}
