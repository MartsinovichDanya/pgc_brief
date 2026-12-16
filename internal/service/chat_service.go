package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
	"github.com/MartsinovichDanya/pgc_brief/internal/llm"
	"github.com/MartsinovichDanya/pgc_brief/internal/repository"
)

const (
	defaultSummaryFetchLimit  = 50
	defaultMaxContextMeetings = 10
	defaultMaxContextRunes    = 12000
	minRemainingContextRunes  = 200
)

// ChatService предоставляет бизнес-логику для работы с чатом.
type ChatService struct {
	meetingRepo        repository.MeetingRepository
	transcriptionRepo  repository.TranscriptionRepository
	summaryRepo        repository.SummaryRepository
	chatRepo           repository.ChatMessageRepository
	llmClient          llm.Client
	summaryFetchLimit  int
	maxContextMeetings int
	maxContextRunes    int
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
		meetingRepo:        meetingRepo,
		transcriptionRepo:  transcriptionRepo,
		summaryRepo:        summaryRepo,
		chatRepo:           chatRepo,
		llmClient:          llmClient,
		summaryFetchLimit:  defaultSummaryFetchLimit,
		maxContextMeetings: defaultMaxContextMeetings,
		maxContextRunes:    defaultMaxContextRunes,
	}
}

// AskQuestion задаёт вопрос LLM по материалам встречи или всем встречам пользователя.
func (s *ChatService) AskQuestion(ctx context.Context, userID string, meetingID *string, question string) (string, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return "", fmt.Errorf("question is empty")
	}

	var contextText string

	if meetingID != nil {
		meetingContext, err := s.buildMeetingContext(ctx, userID, *meetingID)
		if err != nil {
			return "", fmt.Errorf("failed to build meeting context: %w", err)
		}
		contextText = meetingContext
	} else {
		userContext, err := s.buildUserContext(ctx, userID, question)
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

// buildMeetingContext формирует ограниченный по размеру контекст для конкретной встречи.
func (s *ChatService) buildMeetingContext(ctx context.Context, userID, meetingID string) (string, error) {
	_, err := s.meetingRepo.GetByIDAndUserID(ctx, meetingID, userID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return "", domain.ErrAccessDenied
		}
		return "", fmt.Errorf("failed to get meeting: %w", err)
	}

	transcription, err := s.transcriptionRepo.GetByMeetingID(ctx, meetingID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return "", fmt.Errorf("failed to get transcription: %w", err)
	}

	summary, err := s.summaryRepo.GetByMeetingID(ctx, meetingID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return "", fmt.Errorf("failed to get summary: %w", err)
	}

	var parts []string
	remaining := s.maxContextRunes

	// Выжимка компактнее и информативнее — добавляем её первой.
	if summary != nil && strings.TrimSpace(summary.Text) != "" {
		block := fmt.Sprintf("Краткая выжимка:\n%s", strings.TrimSpace(summary.Text))
		block = truncateToRunes(block, remaining)
		parts = append(parts, block)
		remaining -= utf8.RuneCountInString(block) + 2
	}

	if transcription != nil && strings.TrimSpace(transcription.Text) != "" && remaining >= minRemainingContextRunes {
		block := fmt.Sprintf("Транскрипция встречи:\n%s", strings.TrimSpace(transcription.Text))
		block = truncateToRunes(block, remaining)
		parts = append(parts, block)
	}

	if len(parts) == 0 {
		return "", fmt.Errorf("no data available for meeting %s", meetingID)
	}

	return strings.Join(parts, "\n\n"), nil
}

// buildUserContext выбирает наиболее релевантные и свежие выжимки в пределах лимита контекста.
func (s *ChatService) buildUserContext(ctx context.Context, userID, question string) (string, error) {
	summaries, err := s.summaryRepo.GetAllByUserID(ctx, userID, s.summaryFetchLimit)
	if err != nil {
		return "", fmt.Errorf("failed to get summaries: %w", err)
	}

	type scoredSummary struct {
		summary domain.Summary
		score   int
	}

	queryTokens := tokenizeQuery(question)
	candidates := make([]scoredSummary, 0, len(summaries))
	for _, sum := range summaries {
		if strings.TrimSpace(sum.Text) == "" {
			continue
		}
		candidates = append(candidates, scoredSummary{
			summary: sum,
			score:   scoreRelevance(sum.Text, queryTokens),
		})
	}

	if len(candidates) == 0 {
		return "", fmt.Errorf("no meetings data available for user")
	}

	// Сначала наиболее релевантные вопросу, при равной релевантности — более свежие.
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].summary.CreatedAt.After(candidates[j].summary.CreatedAt)
	})

	if len(candidates) > s.maxContextMeetings {
		candidates = candidates[:s.maxContextMeetings]
	}

	var parts []string
	remaining := s.maxContextRunes

	for i, c := range candidates {
		if remaining < minRemainingContextRunes && len(parts) > 0 {
			break
		}

		header := fmt.Sprintf("Встреча #%d (от %s):", i+1, c.summary.CreatedAt.Format("2006-01-02"))
		block := fmt.Sprintf("%s\n%s", header, strings.TrimSpace(c.summary.Text))
		blockLen := utf8.RuneCountInString(block)

		if blockLen > remaining {
			block = truncateToRunes(block, remaining)
			parts = append(parts, block)
			break
		}

		parts = append(parts, block)
		remaining -= blockLen + 2 // +2 за разделитель "\n\n"
	}

	return strings.Join(parts, "\n\n"), nil
}

func tokenizeQuery(query string) []string {
	raw := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})

	seen := make(map[string]struct{}, len(raw))
	tokens := make([]string, 0, len(raw))
	for _, tok := range raw {
		if utf8.RuneCountInString(tok) < 3 {
			continue
		}
		if _, ok := seen[tok]; ok {
			continue
		}
		seen[tok] = struct{}{}
		tokens = append(tokens, tok)
	}
	return tokens
}

func scoreRelevance(text string, queryTokens []string) int {
	if len(queryTokens) == 0 {
		return 0
	}

	lower := strings.ToLower(text)
	score := 0
	for _, tok := range queryTokens {
		if strings.Contains(lower, tok) {
			score += 2
			continue
		}
		// Нечёткое совпадение по основе слова (учёт окончаний) для длинных слов.
		runes := []rune(tok)
		if len(runes) >= 5 {
			stem := string(runes[:len(runes)-1])
			if strings.Contains(lower, stem) {
				score++
			}
		}
	}
	return score
}

func truncateToRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	if maxRunes <= 3 {
		return string(runes[:maxRunes])
	}
	return string(runes[:maxRunes-3]) + "..."
}
