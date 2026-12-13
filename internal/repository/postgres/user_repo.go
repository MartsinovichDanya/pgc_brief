package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

// UserRepo — реализация UserRepository для PostgreSQL.
type UserRepo struct {
	db *sqlx.DB
}

// NewUserRepo создаёт новый репозиторий пользователей.
func NewUserRepo(db *sqlx.DB) *UserRepo {
	return &UserRepo{db: db}
}

// Create создаёт нового пользователя.
func (r *UserRepo) Create(ctx context.Context, user *domain.User) error {
	if user == nil {
		return fmt.Errorf("user must not be nil")
	}

	query := `
		INSERT INTO users (id, external_id, source, password_hash, created_at)
		VALUES ($1, $2, $3, $4, $5)
	`
	_, err := r.db.ExecContext(ctx, query, user.ID, user.ExternalID, user.Source, user.PasswordHash, user.CreatedAt)
	if err != nil {
		return fmt.Errorf("failed to create user: %w", err)
	}
	return nil
}

// GetByExternalID находит пользователя по внешнему ID и источнику.
func (r *UserRepo) GetByExternalID(ctx context.Context, externalID, source string) (*domain.User, error) {
	query := `
		SELECT id, external_id, source, password_hash, created_at
		FROM users
		WHERE external_id = $1 AND source = $2
	`
	var user domain.User
	err := r.db.GetContext(ctx, &user, query, externalID, source)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("failed to get user by external_id: %w", err)
	}
	return &user, nil
}

// GetByID находит пользователя по ID.
func (r *UserRepo) GetByID(ctx context.Context, id string) (*domain.User, error) {
	query := `
		SELECT id, external_id, source, password_hash, created_at
		FROM users
		WHERE id = $1
	`
	var user domain.User
	err := r.db.GetContext(ctx, &user, query, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("failed to get user by id: %w", err)
	}
	return &user, nil
}
