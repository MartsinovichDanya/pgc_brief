package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

func TestAccessControl_UserIsolation(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()

	ctx := context.Background()

	// Создаём таблицу meetings для теста (включая title и FK на users).
	_, err := repo.db.Exec(`
		CREATE TABLE IF NOT EXISTS meetings (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
			title TEXT NOT NULL DEFAULT '',
			file_name TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'created',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`)
	require.NoError(t, err)

	// Создаём двух пользователей
	user1 := domain.User{ID: "11111111-1111-1111-1111-111111111111", ExternalID: "user1", Source: "cli", CreatedAt: time.Now()}
	user2 := domain.User{ID: "22222222-2222-2222-2222-222222222222", ExternalID: "user2", Source: "cli", CreatedAt: time.Now()}

	err = repo.Create(ctx, &user1)
	require.NoError(t, err)
	err = repo.Create(ctx, &user2)
	require.NoError(t, err)

	// Создаём встречу для user1
	meetingRepo := NewMeetingRepo(repo.db)
	meetingTx := NewMeetingTaskTx(repo.db)
	meeting1 := &domain.Meeting{
		ID:        "33333333-3333-3333-3333-333333333333",
		UserID:    user1.ID,
		Title:     "User1 meeting",
		FileName:  "test1.mp3",
		Status:    "created",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	err = meetingRepo.Create(ctx, meeting1)
	require.NoError(t, err)

	// user1 может получить свою встречу
	found, err := meetingRepo.GetByIDAndUserID(ctx, meeting1.ID, user1.ID)
	assert.NoError(t, err)
	assert.NotNil(t, found)
	assert.Equal(t, meeting1.Title, found.Title)

	// user2 НЕ может получить встречу user1
	found, err = meetingRepo.GetByIDAndUserID(ctx, meeting1.ID, user2.ID)
	assert.Error(t, err)
	assert.Nil(t, found)
	assert.ErrorIs(t, err, domain.ErrNotFound)

	// user2 НЕ может переименовать встречу user1
	err = meetingRepo.UpdateTitle(ctx, meeting1.ID, user2.ID, "Hacked title")
	assert.ErrorIs(t, err, domain.ErrNotFound)

	// user2 НЕ может удалить встречу user1 (ни через MeetingRepo, ни через MeetingTaskTx)
	err = meetingRepo.DeleteByUserID(ctx, meeting1.ID, user2.ID)
	assert.ErrorIs(t, err, domain.ErrNotFound)

	err = meetingTx.DeleteMeetingCascade(ctx, meeting1.ID, user2.ID)
	assert.ErrorIs(t, err, domain.ErrNotFound)

	// user2 не видит встречу user1 в списке
	meetings, total, err := meetingRepo.ListByUserID(ctx, user2.ID, 10, 0)
	assert.NoError(t, err)
	assert.Equal(t, 0, total)
	assert.Empty(t, meetings)

	// user1 по-прежнему видит свою встречу с исходным названием
	meetings, total, err = meetingRepo.ListByUserID(ctx, user1.ID, 10, 0)
	assert.NoError(t, err)
	assert.Equal(t, 1, total)
	require.Len(t, meetings, 1)
	assert.Equal(t, "User1 meeting", meetings[0].Title)
}
