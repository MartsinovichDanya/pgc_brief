package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
	"github.com/MartsinovichDanya/pgc_brief/internal/llm"
	"github.com/MartsinovichDanya/pgc_brief/internal/repository"
)

// ChatService предоставляет бизнес-логику для работы с чатом.
type ChatService struct {
	meetingRepo       repository.MeetingRepository
	transcriptionRepo repository.TranscriptionRepository
	summaryRepo       repository.SummaryRepository
	chatRepo          repository.ChatMessageRepository
	llmClient         llm.Client
}

// NewChatService создаёт новый сервис чата.
func NewChatService(
	meetingRepo repository.MeetingRepository,
	transcriptionRepo repository.TranscriptionRepository,
	summaryRepo repository.SummaryRepository,
	chatRepo repository.ChatMessageRepository,
	llmClient llm.Client,
) *ChatService {
	return &ChatService{
		meetingRepo:       meetingRepo,
		transcriptionRepo: transcriptionRepo,
		summaryRepo:       summaryRepo,
		chatRepo:          chatRepo,
		llmClient:         llmClient,
	}
}

// AskQuestion задаёт вопрос LLM по материалам встречи или всем встречам пользователя.
func (s *ChatService) AskQuestion(ctx context.Context, userID string, meetingID *string, question string) (string, error) {
	if question == "" {
		return "", fmt.Errorf("question is empty")
	}

	var contextText string

	if meetingID != nil {
		// Вопрос по конкретной встрече
		meetingContext, err := s.buildMeetingContext(ctx, userID, *meetingID)
		if err != nil {
			return "", fmt.Errorf("failed to build meeting context: %w", err)
		}
		contextText = meetingContext
	} else {
		// Вопрос по всем встречам пользователя
		userContext, err := s.buildUserContext(ctx, userID)
		if err != nil {
			return "", fmt.Errorf("failed to build user context: %w", err)
		}
		contextText = userContext
	}

	// Задаём вопрос LLM
	answer, err := s.llmClient.Chat(ctx, contextText, question)
	if err != nil {
		return "", fmt.Errorf("failed to get answer from LLM: %w", err)
	}

	// Сохраняем сообщение чата
	chatMessage := &domain.ChatMessage{
		ID:        uuid.New().String(),
		MeetingID: meetingID,
		UserID:    userID,
		Question:  question,
		Answer:    answer,
		CreatedAt: time.Now(),
	}

	if err := s.chatRepo.Save(ctx, chatMessage); err != nil {
		return "", fmt.Errorf("failed to save chat message: %w", err)
	}

	return answer, nil
}

// buildMeetingContext формирует контекст для конкретной встречи.
func (s *ChatService) buildMeetingContext(ctx context.Context, userID, meetingID string) (string, error) {
	// Проверяем права доступа
	_, err := s.meetingRepo.GetByIDAndUserID(ctx, meetingID, userID)
	if err != nil {
		return "", domain.ErrAccessDenied
	}

	// Получаем транскрипцию
	transcription, err := s.transcriptionRepo.GetByMeetingID(ctx, meetingID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return "", fmt.Errorf("failed to get transcription: %w", err)
	}

	// Получаем выжимку
	summary, err := s.summaryRepo.GetByMeetingID(ctx, meetingID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return "", fmt.Errorf("failed to get summary: %w", err)
	}

	// Формируем контекст
	var parts []string
	if transcription != nil {
		parts = append(parts, fmt.Sprintf("Транскрипция встречи:\n%s", transcription.Text))
	}
	if summary != nil {
		parts = append(parts, fmt.Sprintf("Краткая выжимка:\n%s", summary.Text))
	}

	if len(parts) == 0 {
		return "", fmt.Errorf("no data available for meeting %s", meetingID)
	}

	return strings.Join(parts, "\n\n"), nil
}

// buildUserContext формирует контекст из всех встреч пользователя.
func (s *ChatService) buildUserContext(ctx context.Context, userID string) (string, error) {
	// Получаем все выжимки пользователя
	summaries, err := s.summaryRepo.GetAllByUserID(ctx, userID)
	if err != nil {
		return "", fmt.Errorf("failed to get summaries: %w", err)
	}

	if len(summaries) == 0 {
		return "", fmt.Errorf("no meetings data available for user")
	}

	// Формируем контекст из всех выжимок
	var parts []string
	for i, summary := range summaries {
		parts = append(parts, fmt.Sprintf("Встреча #%d:\n%s", i+1, summary.Text))
	}

	return strings.Join(parts, "\n\n"), nil
}
