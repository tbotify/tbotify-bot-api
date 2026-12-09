package events

import (
	"common/models"
	"time"
)

const TopicOrderEvents = "payments.order-events"

const (
	EventOrderPaid      = "order.paid"
	EventOrderCancelled = "order.cancelled"
	EventOrderExpired   = "order.expired"
)

type OrderEvent struct {
	Type           string             `json:"type"`
	OrderID        int64              `json:"order_id"`
	MerchantID     int64              `json:"merchant_id"`
	TelegramID     int64              `json:"telegram_id"`
	ItemID         string             `json:"item_id"`
	AmountMinor    int64              `json:"amount_minor"`
	Currency       string             `json:"currency"`
	PreviousStatus models.OrderStatus `json:"previous_status"`
	OccurredAt     time.Time          `json:"occurred_at"`
}
