package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"common/models"
	apperrors "common/network/errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	MERCHANT_COLUMNS = "id, alias, config, created_at, updated_at"
)

type MerchantRepository struct {
	pool *pgxpool.Pool
}

func NewMerchantRepository(pool *pgxpool.Pool) *MerchantRepository {
	return &MerchantRepository{pool: pool}
}

func (r *MerchantRepository) GetByID(ctx context.Context, id int64) (*models.Merchant, error) {
	return scanMerchant(r.pool.QueryRow(ctx,
		"SELECT "+MERCHANT_COLUMNS+" FROM merchants WHERE id=$1", id))
}

func (r *MerchantRepository) GetByAlias(ctx context.Context, alias string) (*models.Merchant, error) {
	return scanMerchant(r.pool.QueryRow(ctx,
		"SELECT "+MERCHANT_COLUMNS+" FROM merchants WHERE alias=$1", alias))
}

func (r *MerchantRepository) Create(ctx context.Context, alias string, cfg models.MerchantConfig) (int64, error) {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return 0, fmt.Errorf("encode config: %w", err)
	}

	var id int64
	err = r.pool.QueryRow(ctx,
		"INSERT INTO merchants (alias, config) VALUES ($1, $2) RETURNING id",
		alias, raw).Scan(&id)
	if err != nil {
		return 0, translate(err)
	}

	return id, nil
}

func (r *MerchantRepository) Update(ctx context.Context, id int64, alias string, cfg models.MerchantConfig) (time.Time, error) {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return time.Time{}, fmt.Errorf("encode config: %w", err)
	}

	var updatedAt time.Time
	err = r.pool.QueryRow(ctx,
		"UPDATE merchants SET alias=$2, config=$3, updated_at=now() WHERE id=$1 RETURNING updated_at",
		id, alias, raw).Scan(&updatedAt)
	if err != nil {
		return time.Time{}, translate(err)
	}

	return updatedAt, nil
}

func (r *MerchantRepository) Delete(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, "DELETE FROM merchants WHERE id=$1", id)
	if err != nil {
		return err
	}

	if tag.RowsAffected() == 0 {
		return models.ErrNotFound
	}

	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanMerchant(row rowScanner) (*models.Merchant, error) {
	var (
		m   models.Merchant
		raw []byte
	)

	if err := row.Scan(&m.ID, &m.Alias, &raw, &m.CreatedAt, &m.UpdatedAt); err != nil {
		return nil, translate(err)
	}

	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &m.Config); err != nil {
			return nil, fmt.Errorf("decode config of merchant %d: %w", m.ID, err)
		}
	}

	return &m, nil
}

func translate(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ErrNotFound
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return apperrors.ErrMerchantAliasTaken
	}

	return err
}
