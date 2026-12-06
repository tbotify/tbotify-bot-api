package models

import "time"

type OrderStatus string

const (
	OrderPending   OrderStatus = "PENDING"
	OrderPaid      OrderStatus = "PAID"
	OrderCancelled OrderStatus = "CANCELLED"
	OrderExpired   OrderStatus = "EXPIRED"
)

type OrderAttribute struct{ ID, Name, Value string }

type Order struct {
	ID             int64
	MerchantID     int64
	TelegramID     int64
	ItemID         string
	ItemTitle      string
	AmountMinor    int64
	Currency       string
	Attributes     []OrderAttribute
	Status         OrderStatus
	Provider       string
	IdempotencyKey string
	ExpiresAt      time.Time
	PaidAt         *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (o *Order) MarkPaid(now time.Time) (changed bool) {
	if o.Status == OrderPaid {
		return false
	}
	o.Status, o.PaidAt = OrderPaid, &now
	return true
}
