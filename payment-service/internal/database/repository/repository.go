package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"common/models"
	"common/models/events"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrOrderNotPending = errors.New("order is not pending")

const (
	ORDER_COLUMNS = "id, merchant_id, telegram_id, item_id, item_title, amount_minor, currency, attributes, status, provider, idempotency_key, expires_at, paid_at, created_at, updated_at"
)

type PaymentRepository struct {
	pool *pgxpool.Pool
}

func NewPaymentRepository(pool *pgxpool.Pool) *PaymentRepository {
	return &PaymentRepository{pool: pool}
}

func (r *PaymentRepository) Get(ctx context.Context, id int64) (*models.Order, error) {
	return scanOrder(r.pool.QueryRow(ctx,
		"SELECT "+ORDER_COLUMNS+" FROM orders WHERE id=$1", id))
}

func (r *PaymentRepository) Create(ctx context.Context, o models.Order) (order *models.Order, created bool, err error) {
	attrs, err := encodeAttributes(o.Attributes)
	if err != nil {
		return nil, false, err
	}

	order, err = scanOrder(r.pool.QueryRow(ctx,
		`INSERT INTO orders (merchant_id, telegram_id, item_id, item_title, amount_minor, currency,
		                     attributes, provider, idempotency_key, expires_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		 ON CONFLICT (merchant_id, telegram_id, idempotency_key) DO NOTHING
		 RETURNING `+ORDER_COLUMNS,
		o.MerchantID, o.TelegramID, o.ItemID, o.ItemTitle, o.AmountMinor, o.Currency,
		attrs, o.Provider, o.IdempotencyKey, o.ExpiresAt))
	switch {
	case err == nil:
		return order, true, nil
	case !errors.Is(err, models.ErrNotFound):
		return nil, false, err
	}

	order, err = scanOrder(r.pool.QueryRow(ctx,
		"SELECT "+ORDER_COLUMNS+" FROM orders WHERE merchant_id=$1 AND telegram_id=$2 AND idempotency_key=$3",
		o.MerchantID, o.TelegramID, o.IdempotencyKey))
	if err != nil {
		return nil, false, err
	}

	return order, false, nil
}

func (r *PaymentRepository) MarkPaid(ctx context.Context, id int64, at time.Time) (changed bool, err error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	var prev models.OrderStatus
	err = tx.QueryRow(ctx, `SELECT status FROM orders WHERE id=$1 FOR UPDATE`, id).Scan(&prev)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return false, models.ErrNotFound
	case err != nil:
		return false, err
	case prev == models.OrderPaid:
		return false, nil
	}

	order, err := scanOrder(tx.QueryRow(ctx,
		`UPDATE orders SET status='PAID', paid_at=$2, updated_at=now()
		 WHERE id=$1
		 RETURNING `+ORDER_COLUMNS,
		id, at))
	if err != nil {
		return false, err
	}

	if err := enqueue(ctx, tx, events.EventOrderPaid, order, prev, at); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}

	return true, nil
}

func (r *PaymentRepository) ListByUser(ctx context.Context, merchantID, telegramID int64, statuses []models.OrderStatus, beforeID int64, limit int) ([]models.Order, error) {
	st := make([]string, 0, len(statuses))
	for _, s := range statuses {
		st = append(st, string(s))
	}

	rows, err := r.pool.Query(ctx,
		"SELECT "+ORDER_COLUMNS+` FROM orders
		 WHERE merchant_id=$1 AND telegram_id=$2
		   AND (cardinality($3::text[]) = 0 OR status = ANY($3))
		   AND ($4::bigint = 0 OR id < $4)
		 ORDER BY id DESC LIMIT $5`,
		merchantID, telegramID, st, beforeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.Order
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *o)
	}

	return out, rows.Err()
}

func (r *PaymentRepository) Cancel(ctx context.Context, merchantID, telegramID, id int64) (*models.Order, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	order, err := scanOrder(tx.QueryRow(ctx,
		`UPDATE orders SET status='CANCELLED', updated_at=now()
		 WHERE id=$1 AND merchant_id=$2 AND telegram_id=$3 AND status='PENDING'
		 RETURNING `+ORDER_COLUMNS,
		id, merchantID, telegramID))
	switch {
	case errors.Is(err, models.ErrNotFound):
		o, err := scanOrder(tx.QueryRow(ctx,
			"SELECT "+ORDER_COLUMNS+" FROM orders WHERE id=$1", id))
		if err != nil {
			return nil, err
		}

		if o.MerchantID != merchantID || o.TelegramID != telegramID {
			return nil, models.ErrNotFound
		}
		if o.Status == models.OrderCancelled {
			return o, nil
		}
		return nil, ErrOrderNotPending
	case err != nil:
		return nil, err
	}

	if err := enqueue(ctx, tx, events.EventOrderCancelled, order, models.OrderPending, time.Now()); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return order, nil
}

func (r *PaymentRepository) ExpirePending(ctx context.Context, now time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, `
WITH expired AS (
    UPDATE orders SET status='EXPIRED', updated_at=now()
    WHERE status='PENDING' AND expires_at <= $1
    RETURNING id, merchant_id, telegram_id, item_id, amount_minor, currency
)
INSERT INTO outbox (topic, key, payload)
SELECT $2::text, id::text,
       jsonb_build_object(
           'type',            $3::text,
           'order_id',        id,
           'merchant_id',     merchant_id,
           'telegram_id',     telegram_id,
           'item_id',         item_id,
           'amount_minor',    amount_minor,
           'currency',        currency,
           'previous_status', $4::text,
           'occurred_at',     now()
       )
FROM expired`,
		now, events.TopicOrderEvents, events.EventOrderExpired, string(models.OrderPending))
	if err != nil {
		return 0, err
	}

	return tag.RowsAffected(), nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func translate(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ErrNotFound
	}

	return err
}

func scanOrder(row rowScanner) (*models.Order, error) {
	var o models.Order

	if err := row.Scan(
		&o.ID, &o.MerchantID, &o.TelegramID, &o.ItemID, &o.ItemTitle, &o.AmountMinor, &o.Currency,
		&o.Attributes, &o.Status, &o.Provider, &o.IdempotencyKey, &o.ExpiresAt, &o.PaidAt, &o.CreatedAt, &o.UpdatedAt,
	); err != nil {
		return nil, translate(err)
	}

	return &o, nil
}

func encodeAttributes(in []models.OrderAttribute) ([]byte, error) {
	if in == nil {
		in = []models.OrderAttribute{}
	}

	raw, err := json.Marshal(in)
	if err != nil {
		return nil, fmt.Errorf("encode attributes: %w", err)
	}

	return raw, nil
}
