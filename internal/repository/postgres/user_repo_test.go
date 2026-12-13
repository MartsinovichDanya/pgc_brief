package postgres

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

func setupTestDB(t *testing.T) (repo *UserRepo, cleanup func()) {
	t.Helper()
	ctx := context.Background()

	postgresContainer, err := postgres.Run(ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("pgc_brief_test"),
		postgres.WithUsername("postgres"),
		postgres.WithPassword("postgres"),
		postgres.BasicWaitStrategies(),
	)
	require.NoError(t, err)

	connString, err := postgresContainer.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)

	db, err := sqlx.Connect("pgx", connString)
	require.NoError(t, err)

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS users (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			external_id TEXT NOT NULL,
			source TEXT NOT NULL,
			password_hash TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			CONSTRAINT uq_users_external_source UNIQUE (external_id, source)
		)
	`)
	require.NoError(t, err)

	repo = NewUserRepo(db)

	cleanup = func() {
		db.Close()
		if termErr := testcontainers.TerminateContainer(postgresContainer); termErr != nil {
			fmt.Printf("failed to terminate container: %v\n", termErr)
		}
	}

	return repo, cleanup
}

func TestUserRepo_CreateAndGet(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()

	ctx := context.Background()

	user := domain.User{
		ID:           "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
		ExternalID:   "user123",
		Source:       "cli",
		PasswordHash: "hashed-password",
	}

	err := repo.Create(ctx, &user)
	require.NoError(t, err)

	found, err := repo.GetByExternalID(ctx, "user123", "cli")
	require.NoError(t, err)
	assert.NotNil(t, found)
	assert.Equal(t, user.ID, found.ID)
	assert.Equal(t, user.ExternalID, found.ExternalID)
	assert.Equal(t, user.PasswordHash, found.PasswordHash)

	found, err = repo.GetByID(ctx, user.ID)
	require.NoError(t, err)
	assert.NotNil(t, found)
	assert.Equal(t, user.ExternalID, found.ExternalID)
	assert.Equal(t, user.PasswordHash, found.PasswordHash)
}

func TestUserRepo_GetByExternalID_NotFound(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()

	ctx := context.Background()

	found, err := repo.GetByExternalID(ctx, "nonexistent", "cli")
	assert.Error(t, err)
	assert.Nil(t, found)
	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestUserRepo_GetOrCreate_Concurrent(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()

	ctx := context.Background()
	const workers = 5

	start := make(chan struct{})
	var wg sync.WaitGroup
	ids := make([]string, workers)
	errs := make([]error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start

			u, err := repo.GetOrCreate(ctx, &domain.User{
				ID:         uuid.New().String(),
				ExternalID: "tg_concurrent",
				Source:     domain.UserSourceTelegram,
				CreatedAt:  time.Now(),
			})
			errs[idx] = err
			if u != nil {
				ids[idx] = u.ID
			}
		}(i)
	}

	close(start)
	wg.Wait()

	for i := 0; i < workers; i++ {
		require.NoError(t, errs[i])
		assert.NotEmpty(t, ids[i])
		assert.Equal(t, ids[0], ids[i])
	}
}
