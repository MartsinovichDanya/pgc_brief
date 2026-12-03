package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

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

// GetOrCreateUser возвращает существующего пользователя или создаёт нового.
func (s *UserService) GetOrCreateUser(ctx context.Context, externalID, source string) (*domain.User, error) {
	// Пытаемся найти существующего пользователя
	user, err := s.userRepo.GetByExternalID(ctx, externalID, source)
	if err == nil {
		return user, nil
	}

	// Если пользователь не найден — создаём нового
	if errors.Is(err, domain.ErrNotFound) {
		newUser := domain.User{
			ID:         uuid.New().String(),
			ExternalID: externalID,
			Source:     source,
			CreatedAt:  time.Now(),
		}

		if createErr := s.userRepo.Create(ctx, newUser); createErr != nil {
			return nil, fmt.Errorf("failed to create user: %w", createErr)
		}

		return &newUser, nil
	}

	// Если произошла другая ошибка — возвращаем её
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
