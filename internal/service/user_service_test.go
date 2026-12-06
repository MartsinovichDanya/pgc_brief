package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

// MockUserRepository — мок репозитория пользователей.
type MockUserRepository struct {
	mock.Mock
}

func (m *MockUserRepository) Create(ctx context.Context, user domain.User) error {
	args := m.Called(ctx, user)
	return args.Error(0)
}

func (m *MockUserRepository) GetByExternalID(ctx context.Context, externalID, source string) (*domain.User, error) {
	args := m.Called(ctx, externalID, source)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.User), args.Error(1)
}

func (m *MockUserRepository) GetByID(ctx context.Context, id string) (*domain.User, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.User), args.Error(1)
}

func TestUserService_GetOrCreateUser_NewUser(t *testing.T) {
	mockRepo := new(MockUserRepository)
	service := NewUserService(mockRepo)

	ctx := context.Background()
	externalID := "user123"
	source := "cli"

	// Пользователь не найден
	mockRepo.On("GetByExternalID", ctx, externalID, source).Return(nil, domain.ErrNotFound)
	mockRepo.On("Create", ctx, mock.AnythingOfType("domain.User")).Return(nil)

	user, err := service.GetOrCreateUser(ctx, externalID, source)

	assert.NoError(t, err)
	assert.NotNil(t, user)
	assert.Equal(t, externalID, user.ExternalID)
	assert.Equal(t, source, user.Source)
	mockRepo.AssertExpectations(t)
}

func TestUserService_GetOrCreateUser_ExistingUser(t *testing.T) {
	mockRepo := new(MockUserRepository)
	service := NewUserService(mockRepo)

	ctx := context.Background()
	externalID := "user123"
	source := "cli"

	existingUser := &domain.User{
		ID:         "existing-uuid",
		ExternalID: externalID,
		Source:     source,
	}

	mockRepo.On("GetByExternalID", ctx, externalID, source).Return(existingUser, nil)

	user, err := service.GetOrCreateUser(ctx, externalID, source)

	assert.NoError(t, err)
	assert.NotNil(t, user)
	assert.Equal(t, "existing-uuid", user.ID)
	mockRepo.AssertExpectations(t)
}
