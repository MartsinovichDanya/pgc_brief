package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

// MockUserRepository — мок репозитория пользователей.
type MockUserRepository struct {
	mock.Mock
}

func (m *MockUserRepository) Create(ctx context.Context, user *domain.User) error {
	args := m.Called(ctx, user)
	return args.Error(0)
}

func (m *MockUserRepository) GetOrCreate(ctx context.Context, user *domain.User) (*domain.User, error) {
	args := m.Called(ctx, user)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.User), args.Error(1)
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
	externalID := "tg_123"
	source := domain.UserSourceTelegram

	mockRepo.On("GetOrCreate", ctx, mock.MatchedBy(func(u *domain.User) bool {
		return u != nil && u.ID != "" && u.ExternalID == externalID && u.Source == source
	})).Return(&domain.User{
		ID:         "new-uuid",
		ExternalID: externalID,
		Source:     source,
	}, nil)

	user, err := service.GetOrCreateUser(ctx, externalID, source)

	assert.NoError(t, err)
	assert.NotNil(t, user)
	assert.Equal(t, "new-uuid", user.ID)
	assert.Equal(t, externalID, user.ExternalID)
	assert.Equal(t, source, user.Source)
	mockRepo.AssertExpectations(t)
}

func TestUserService_GetOrCreateUser_ExistingUser(t *testing.T) {
	mockRepo := new(MockUserRepository)
	service := NewUserService(mockRepo)

	ctx := context.Background()
	externalID := "tg_123"
	source := domain.UserSourceTelegram

	existingUser := &domain.User{
		ID:         "existing-uuid",
		ExternalID: externalID,
		Source:     source,
	}

	mockRepo.On("GetOrCreate", ctx, mock.AnythingOfType("*domain.User")).Return(existingUser, nil)

	user, err := service.GetOrCreateUser(ctx, externalID, source)

	assert.NoError(t, err)
	assert.NotNil(t, user)
	assert.Equal(t, "existing-uuid", user.ID)
	mockRepo.AssertExpectations(t)
}

func TestUserService_RegisterCLIUser_Success(t *testing.T) {
	mockRepo := new(MockUserRepository)
	service := NewUserService(mockRepo)

	ctx := context.Background()
	username := "alice"
	password := "secret123"

	mockRepo.On("GetByExternalID", ctx, username, domain.UserSourceCLI).Return(nil, domain.ErrNotFound)
	mockRepo.On("Create", ctx, mock.MatchedBy(func(u *domain.User) bool {
		return u != nil &&
			u.ExternalID == username &&
			u.Source == domain.UserSourceCLI &&
			u.PasswordHash != "" &&
			u.PasswordHash != password &&
			bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) == nil
	})).Return(nil)

	user, err := service.RegisterCLIUser(ctx, username, password)

	require.NoError(t, err)
	require.NotNil(t, user)
	assert.Equal(t, username, user.ExternalID)
	assert.Equal(t, domain.UserSourceCLI, user.Source)
	assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)))
	mockRepo.AssertExpectations(t)
}

func TestUserService_RegisterCLIUser_AlreadyExists(t *testing.T) {
	mockRepo := new(MockUserRepository)
	service := NewUserService(mockRepo)

	ctx := context.Background()
	username := "alice"

	mockRepo.On("GetByExternalID", ctx, username, domain.UserSourceCLI).Return(&domain.User{
		ID:         "existing-id",
		ExternalID: username,
		Source:     domain.UserSourceCLI,
	}, nil)

	user, err := service.RegisterCLIUser(ctx, username, "secret123")

	assert.Nil(t, user)
	assert.ErrorIs(t, err, domain.ErrAlreadyExists)
	mockRepo.AssertExpectations(t)
}

func TestUserService_RegisterCLIUser_Validation(t *testing.T) {
	mockRepo := new(MockUserRepository)
	service := NewUserService(mockRepo)
	ctx := context.Background()

	user, err := service.RegisterCLIUser(ctx, "   ", "secret123")
	assert.Error(t, err)
	assert.Nil(t, user)

	user, err = service.RegisterCLIUser(ctx, "alice", "123")
	assert.Error(t, err)
	assert.Nil(t, user)

	mockRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestUserService_AuthenticateCLIUser_Success(t *testing.T) {
	mockRepo := new(MockUserRepository)
	service := NewUserService(mockRepo)

	ctx := context.Background()
	username := "alice"
	password := "secret123"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require.NoError(t, err)

	existingUser := &domain.User{
		ID:           "user-uuid",
		ExternalID:   username,
		Source:       domain.UserSourceCLI,
		PasswordHash: string(hash),
	}

	mockRepo.On("GetByExternalID", ctx, username, domain.UserSourceCLI).Return(existingUser, nil)

	user, err := service.AuthenticateCLIUser(ctx, username, password)

	require.NoError(t, err)
	assert.Equal(t, existingUser.ID, user.ID)
	mockRepo.AssertExpectations(t)
}

func TestUserService_AuthenticateCLIUser_WrongPassword(t *testing.T) {
	mockRepo := new(MockUserRepository)
	service := NewUserService(mockRepo)

	ctx := context.Background()
	username := "alice"
	hash, err := bcrypt.GenerateFromPassword([]byte("correct-pass"), bcrypt.MinCost)
	require.NoError(t, err)

	mockRepo.On("GetByExternalID", ctx, username, domain.UserSourceCLI).Return(&domain.User{
		ID:           "user-uuid",
		ExternalID:   username,
		Source:       domain.UserSourceCLI,
		PasswordHash: string(hash),
	}, nil)

	user, err := service.AuthenticateCLIUser(ctx, username, "wrong-pass")

	assert.Nil(t, user)
	assert.ErrorIs(t, err, domain.ErrInvalidCredentials)
	mockRepo.AssertExpectations(t)
}

func TestUserService_AuthenticateCLIUser_NotFound(t *testing.T) {
	mockRepo := new(MockUserRepository)
	service := NewUserService(mockRepo)

	ctx := context.Background()
	mockRepo.On("GetByExternalID", ctx, "unknown", domain.UserSourceCLI).Return(nil, domain.ErrNotFound)

	user, err := service.AuthenticateCLIUser(ctx, "unknown", "secret123")

	assert.Nil(t, user)
	assert.ErrorIs(t, err, domain.ErrInvalidCredentials)
	mockRepo.AssertExpectations(t)
}
