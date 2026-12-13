package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
	"github.com/MartsinovichDanya/pgc_brief/internal/repository"
)

// UserService предоставляет бизнес-логику для работы с пользователями.
type UserService struct {
	userRepo repository.UserRepository
}

// NewUserService создаёт новый сервис пользователей.
func NewUserService(userRepo repository.UserRepository) *UserService {
	return &UserService{userRepo: userRepo}
}

// RegisterCLIUser регистрирует нового CLI-пользователя с паролем.
func (s *UserService) RegisterCLIUser(ctx context.Context, username, password string) (*domain.User, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return nil, fmt.Errorf("username is required")
	}
	if len(password) < 6 {
		return nil, fmt.Errorf("password must be at least 6 characters")
	}

	_, err := s.userRepo.GetByExternalID(ctx, username, domain.UserSourceCLI)
	if err == nil {
		return nil, domain.ErrAlreadyExists
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return nil, fmt.Errorf("failed to check existing user: %w", err)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	newUser := &domain.User{
		ID:           uuid.New().String(),
		ExternalID:   username,
		Source:       domain.UserSourceCLI,
		PasswordHash: string(hash),
		CreatedAt:    time.Now(),
	}

	if createErr := s.userRepo.Create(ctx, newUser); createErr != nil {
		return nil, fmt.Errorf("failed to create user: %w", createErr)
	}

	return newUser, nil
}

// AuthenticateCLIUser проверяет логин и пароль CLI-пользователя.
func (s *UserService) AuthenticateCLIUser(ctx context.Context, username, password string) (*domain.User, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, domain.ErrInvalidCredentials
	}

	user, err := s.userRepo.GetByExternalID(ctx, username, domain.UserSourceCLI)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.ErrInvalidCredentials
		}
		return nil, fmt.Errorf("failed to get user: %w", err)
	}

	if user.PasswordHash == "" {
		return nil, domain.ErrInvalidCredentials
	}

	if cmpErr := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); cmpErr != nil {
		return nil, domain.ErrInvalidCredentials
	}

	return user, nil
}

// GetOrCreateUser возвращает существующего пользователя или создаёт нового (для доверенных источников, например Telegram-бота).
func (s *UserService) GetOrCreateUser(ctx context.Context, externalID, source string) (*domain.User, error) {
	user, err := s.userRepo.GetByExternalID(ctx, externalID, source)
	if err == nil {
		return user, nil
	}

	if errors.Is(err, domain.ErrNotFound) {
		newUser := &domain.User{
			ID:         uuid.New().String(),
			ExternalID: externalID,
			Source:     source,
			CreatedAt:  time.Now(),
		}

		if createErr := s.userRepo.Create(ctx, newUser); createErr != nil {
			return nil, fmt.Errorf("failed to create user: %w", createErr)
		}

		return newUser, nil
	}

	return nil, fmt.Errorf("failed to get user by external_id: %w", err)
}

// GetUserByID возвращает пользователя по ID.
func (s *UserService) GetUserByID(ctx context.Context, id string) (*domain.User, error) {
	user, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get user by id: %w", err)
	}
	return user, nil
}
