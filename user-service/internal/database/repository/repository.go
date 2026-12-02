package repository

import (
	"common/models"
	"context"
	"errors"

	apperrors "common/network/errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	USER_COLUMNS = "id, role, telegram_id, created_at, updated_at"
)

type UserRepository struct {
	pool *pgxpool.Pool
}

func NewUserRepository(pool *pgxpool.Pool) *UserRepository {
	return &UserRepository{pool: pool}
}

func (repo *UserRepository) Get(ctx context.Context, telegramID string) (*models.User, error) {
	return repo.getByTelegramID(ctx, telegramID)
}

func (repo *UserRepository) Create(ctx context.Context, telegramID string) (int64, error) {
	var id int64

	err := repo.pool.QueryRow(ctx,
		"INSERT INTO users (telegram_id) VALUES ($1) RETURNING id", telegramID).
		Scan(&id)
	if err != nil {
		return 0, translate(err)
	}

	return id, nil
}

func (repo *UserRepository) Delete(ctx context.Context, telegramID string) error {
	tag, err := repo.pool.Exec(ctx, "DELETE FROM users WHERE telegram_id=$1", telegramID)
	if err != nil {
		return err
	}

	if tag.RowsAffected() == 0 {
		return models.ErrNotFound
	}

	return nil
}

func (repo *UserRepository) getByTelegramID(ctx context.Context, telegramID string) (*models.User, error) {
	var user models.User

	err := repo.pool.QueryRow(ctx,
		"SELECT "+USER_COLUMNS+" FROM users WHERE telegram_id=$1", telegramID).
		Scan(&user.ID, &user.Role, &user.TelegramId, &user.CreatedAt, &user.UpdatedAt)
	if err != nil {
		return nil, translate(err)
	}

	return &user, nil
}

func translate(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ErrNotFound
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return apperrors.ErrTelegramIdTaken
	}

	return err
}
