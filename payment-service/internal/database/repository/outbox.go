package repository

import (
	"common/models"
	"common/models/events"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

func enqueue(
	ctx context.Context,
	tx pgx.Tx,
	eventType string,
	o *models.Order,
	prev models.OrderStatus,
	at time.Time,
) error {
	payload, err := json.Marshal(events.OrderEvent{
		Type:           eventType,
		OrderID:        o.ID,
		MerchantID:     o.MerchantID,
		TelegramID:     o.TelegramID,
		ItemID:         o.ItemID,
		AmountMinor:    o.AmountMinor,
		Currency:       o.Currency,
		PreviousStatus: prev,
		OccurredAt:     at.UTC(),
	})
	if err != nil {
		return fmt.Errorf("encode %s event: %w", eventType, err)
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO outbox (topic, key, payload) VALUES ($1, $2, $3)`,
		events.TopicOrderEvents, strconv.FormatInt(o.ID, 10), payload,
	); err != nil {
		return fmt.Errorf("enqueue %s event: %w", eventType, err)
	}

	return nil
}
