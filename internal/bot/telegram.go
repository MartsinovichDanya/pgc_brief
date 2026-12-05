package bot

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.uber.org/zap"
	tele "gopkg.in/telebot.v3"

	httpclient "github.com/MartsinovichDanya/pgc_brief/internal/client/http"
)

// TelegramBot — Telegram-бот для взаимодействия с системой.
type TelegramBot struct {
	bot        *tele.Bot
	httpClient *httpclient.Client
	logger     *zap.Logger
}

// NewTelegramBot создаёт новый Telegram-бот.
func NewTelegramBot(token, apiURL string, logger *zap.Logger) (*TelegramBot, error) {
	pref := tele.Settings{
		Token:  token,
		Poller: &tele.LongPoller{Timeout: 10 * time.Second},
	}

	b, err := tele.NewBot(pref)
	if err != nil {
		return nil, fmt.Errorf("failed to create telegram bot: %w", err)
	}

	httpCl := httpclient.NewClient(apiURL, 60*time.Second)

	return &TelegramBot{
		bot:        b,
		httpClient: httpCl,
		logger:     logger,
	}, nil
}

// Start запускает Telegram-бот.
func (tb *TelegramBot) Start() {
	tb.logger.Info("starting telegram bot")

	tb.registerHandlers()

	tb.bot.Start()
}

// Stop останавливает Telegram-бот.
func (tb *TelegramBot) Stop() {
	tb.logger.Info("stopping telegram bot")
	tb.bot.Stop()
}

// getUserUUID регистрирует пользователя (если нужно) и возвращает его UUID.
func (tb *TelegramBot) getUserUUID(ctx context.Context, telegramID int64) (string, error) {
	externalID := fmt.Sprintf("tg_%d", telegramID)
	user, err := tb.httpClient.Start(ctx, externalID, "telegram")
	if err != nil {
		return "", fmt.Errorf("failed to get or create user: %w", err)
	}
	return user.ID, nil
}

// registerHandlers регистрирует все обработчики команд.
func (tb *TelegramBot) registerHandlers() {
	tb.bot.Handle("/start", tb.handleStart)
	tb.bot.Handle("/list", tb.handleList)
	tb.bot.Handle("/status", tb.handleStatus)
	tb.bot.Handle("/get", tb.handleGet)
	tb.bot.Handle("/find", tb.handleFind)
	tb.bot.Handle("/chat", tb.handleChat)
	tb.bot.Handle("/retry", tb.handleRetry)
	tb.bot.Handle("/delete", tb.handleDelete)

	tb.bot.Handle(tele.OnVoice, tb.handleVoice)
	tb.bot.Handle(tele.OnAudio, tb.handleAudio)
	tb.bot.Handle(tele.OnDocument, tb.handleDocument)
	tb.bot.Handle(tele.OnText, tb.handleText)
}

// handleStart обрабатывает команду /start.
func (tb *TelegramBot) handleStart(c tele.Context) error {
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to start user", zap.Error(err))
		return c.Send("❌ Ошибка регистрации. Попробуйте позже.")
	}

	tb.logger.Info("user registered via telegram",
		zap.String("user_id", userID),
		zap.Int64("telegram_id", c.Sender().ID),
	)

	welcome := fmt.Sprintf(
		"✅ Добро пожаловать!\n\n"+
			"Вы зарегистрированы в системе конспектирования встреч.\n"+
			"Ваш ID: `%s`\n\n"+
			"📋 Доступные команды:\n"+
			"/list — список встреч\n"+
			"/status <id> — статус обработки\n"+
			"/get <id> — информация о встрече\n"+
			"/find <keyword> — поиск\n"+
			"/chat <question> — вопрос к LLM\n"+
			"/retry <id> — повторная обработка\n"+
			"/delete <id> — удаление встречи\n\n"+
			"🎤 Отправьте голосовое сообщение или аудиофайл для обработки.",
		userID,
	)

	return c.Send(welcome)
}

// handleList обрабатывает команду /list.
func (tb *TelegramBot) handleList(c tele.Context) error {
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	meetings, total, listErr := tb.httpClient.List(ctx, userID)
	if listErr != nil {
		tb.logger.Error("failed to list meetings", zap.Error(listErr))
		return c.Send("❌ Ошибка получения списка встреч.")
	}

	if len(meetings) == 0 {
		return c.Send("📭 Встречи не найдены.")
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("📋 Список встреч (всего: %d)\n\n", total))

	for _, m := range meetings {
		shortID := m.ID
		if len(shortID) > 8 {
			shortID = shortID[:8] + "..."
		}
		sb.WriteString(fmt.Sprintf(
			"🆔 `%s`\n📅 %s\n📊 %s\n📁 %s\n\n",
			shortID,
			m.CreatedAt.Format("2006-01-02 15:04"),
			m.Status,
			filepath.Base(m.FileName),
		))
	}

	return c.Send(sb.String())
}

// handleStatus обрабатывает команду /status.
func (tb *TelegramBot) handleStatus(c tele.Context) error {
	args := c.Args()
	if len(args) == 0 {
		return c.Send("❌ Укажите ID встречи: /status <meeting_id>")
	}

	meetingID := args[0]
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	task, statusErr := tb.httpClient.Status(ctx, userID, meetingID)
	if statusErr != nil {
		tb.logger.Error("failed to get status", zap.Error(statusErr))
		return c.Send("❌ Ошибка получения статуса. Проверьте ID встречи.")
	}

	statusEmoji := map[string]string{
		"created":     "🆕",
		"processing":  "⏳",
		"transcribed": "📝",
		"summarized":  "📋",
		"completed":   "✅",
		"failed":      "❌",
	}

	emoji := statusEmoji[string(task.Status)]
	if emoji == "" {
		emoji = "❓"
	}

	shortMeetingID := task.MeetingID
	if len(shortMeetingID) > 8 {
		shortMeetingID = shortMeetingID[:8] + "..."
	}

	msg := fmt.Sprintf(
		"📊 Статус обработки\n\n"+
			"%s Статус: %s\n"+
			"🆔 Meeting ID: `%s`\n"+
			"📅 Создано: %s\n"+
			"🔄 Обновлено: %s",
		emoji,
		task.Status,
		shortMeetingID,
		task.CreatedAt.Format("2006-01-02 15:04:05"),
		task.UpdatedAt.Format("2006-01-02 15:04:05"),
	)

	if task.Error != "" {
		msg += fmt.Sprintf("\n\n❌ Ошибка:\n%s", task.Error)
	}

	return c.Send(msg)
}

// handleGet обрабатывает команду /get — возвращает транскрипцию встречи.
func (tb *TelegramBot) handleGet(c tele.Context) error {
	args := c.Args()
	if len(args) == 0 {
		return c.Send("❌ Укажите ID встречи: /get <meeting_id>")
	}

	meetingID := args[0]
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	result, getErr := tb.httpClient.GetFull(ctx, userID, meetingID)
	if getErr != nil {
		tb.logger.Error("failed to get meeting", zap.Error(getErr))
		return c.Send("❌ Ошибка получения информации о встрече.")
	}

	// Отправляем метаинформацию
	header := fmt.Sprintf(
		"📄 Встреча: `%s`\n📁 Файл: %s\n📊 Статус: %s\n📅 %s",
		result.Meeting.ID,
		filepath.Base(result.Meeting.FileName),
		result.Meeting.Status,
		result.Meeting.CreatedAt.Format("2006-01-02 15:04:05"),
	)

	if err := c.Send(header); err != nil {
		return err
	}

	// Отправляем транскрипцию
	if result.Transcription != nil {
		// Telegram ограничивает длину сообщения 4096 символами
		text := result.Transcription.Text
		if len(text) > 4000 {
			text = text[:4000] + "\n\n... (обрезано)"
		}
		if sendErr := c.Send(fmt.Sprintf("📝 Транскрипция:\n\n%s", text)); sendErr != nil {
			tb.logger.Error("failed to send transcription", zap.Error(sendErr))
		}
	} else {
		if sendErr := c.Send("📝 Транскрипция: ещё не готова"); sendErr != nil {
			tb.logger.Error("failed to send message", zap.Error(sendErr))
		}
	}

	// Отправляем выжимку
	if result.Summary != nil {
		if sendErr := c.Send(fmt.Sprintf("📋 Краткая выжимка:\n\n%s", result.Summary.Text)); sendErr != nil {
			tb.logger.Error("failed to send summary", zap.Error(sendErr))
		}
	}

	return nil
}

// handleFind обрабатывает команду /find.
func (tb *TelegramBot) handleFind(c tele.Context) error {
	args := c.Args()
	if len(args) == 0 {
		return c.Send("❌ Укажите ключевое слово: /find <keyword>")
	}

	keyword := strings.Join(args, " ")
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	meetings, searchErr := tb.httpClient.Search(ctx, userID, keyword)
	if searchErr != nil {
		tb.logger.Error("failed to search meetings", zap.Error(searchErr))
		return c.Send("❌ Ошибка поиска.")
	}

	if len(meetings) == 0 {
		return c.Send(fmt.Sprintf("🔍 Встречи по запросу '%s' не найдены.", keyword))
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("🔍 Результаты поиска по '%s' (найдено: %d)\n\n", keyword, len(meetings)))

	for _, m := range meetings {
		shortID := m.ID
		if len(shortID) > 8 {
			shortID = shortID[:8] + "..."
		}
		sb.WriteString(fmt.Sprintf(
			"🆔 `%s`\n📅 %s\n📊 %s\n📁 %s\n\n",
			shortID,
			m.CreatedAt.Format("2006-01-02 15:04"),
			m.Status,
			filepath.Base(m.FileName),
		))
	}

	return c.Send(sb.String())
}

// handleChat обрабатывает команду /chat.
func (tb *TelegramBot) handleChat(c tele.Context) error {
	args := c.Args()
	if len(args) == 0 {
		return c.Send("❌ Укажите вопрос: /chat <question>")
	}

	question := strings.Join(args, " ")
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	answer, chatErr := tb.httpClient.Chat(ctx, userID, nil, question)
	if chatErr != nil {
		tb.logger.Error("failed to chat", zap.Error(chatErr))
		return c.Send("❌ Ошибка получения ответа от LLM.")
	}

	msg := fmt.Sprintf("💬 Вопрос: %s\n\n🤖 Ответ:\n%s", question, answer)
	return c.Send(msg)
}

// handleRetry обрабатывает команду /retry.
func (tb *TelegramBot) handleRetry(c tele.Context) error {
	args := c.Args()
	if len(args) == 0 {
		return c.Send("❌ Укажите ID встречи: /retry <meeting_id>")
	}

	meetingID := args[0]
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	task, retryErr := tb.httpClient.Retry(ctx, userID, meetingID)
	if retryErr != nil {
		tb.logger.Error("failed to retry", zap.Error(retryErr))
		return c.Send("❌ Ошибка повторной обработки. Проверьте статус задачи.")
	}

	shortTaskID := task.ID
	if len(shortTaskID) > 8 {
		shortTaskID = shortTaskID[:8] + "..."
	}

	msg := fmt.Sprintf(
		"✅ Задача перезапущена\n\n"+
			"🆔 Task ID: `%s`\n"+
			"📊 Статус: %s",
		shortTaskID,
		task.Status,
	)

	return c.Send(msg)
}

// handleDelete обрабатывает команду /delete.
func (tb *TelegramBot) handleDelete(c tele.Context) error {
	args := c.Args()
	if len(args) == 0 {
		return c.Send("❌ Укажите ID встречи: /delete <meeting_id>")
	}

	meetingID := args[0]
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	if deleteErr := tb.httpClient.Delete(ctx, userID, meetingID); deleteErr != nil {
		tb.logger.Error("failed to delete", zap.Error(deleteErr))
		return c.Send("❌ Ошибка удаления встречи.")
	}

	shortID := meetingID
	if len(shortID) > 8 {
		shortID = shortID[:8] + "..."
	}

	return c.Send(fmt.Sprintf("✅ Встреча `%s` удалена.", shortID))
}

// handleVoice обрабатывает голосовые сообщения.
func (tb *TelegramBot) handleVoice(c tele.Context) error {
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	tb.logger.Info("voice message received",
		zap.Int64("telegram_id", c.Sender().ID),
		zap.Int("duration", c.Message().Voice.Duration),
	)

	voiceFile := c.Message().Voice.File
	filePath, downloadErr := tb.downloadFile(&voiceFile)
	if downloadErr != nil {
		tb.logger.Error("failed to download voice", zap.Error(downloadErr))
		return c.Send("❌ Ошибка загрузки голосового сообщения.")
	}
	defer os.Remove(filePath)

	meeting, task, loadErr := tb.httpClient.Load(ctx, userID, filePath)
	if loadErr != nil {
		tb.logger.Error("failed to load voice", zap.Error(loadErr))
		return c.Send("❌ Ошибка создания задачи обработки.")
	}

	shortMeetingID := meeting.ID
	if len(shortMeetingID) > 8 {
		shortMeetingID = shortMeetingID[:8] + "..."
	}
	shortTaskID := task.ID
	if len(shortTaskID) > 8 {
		shortTaskID = shortTaskID[:8] + "..."
	}

	msg := fmt.Sprintf(
		"✅ Голосовое сообщение загружено\n\n"+
			"🆔 Meeting ID: `%s`\n"+
			"🆔 Task ID: `%s`\n"+
			"📊 Статус: %s\n\n"+
			"Используйте /status %s для проверки прогресса.",
		shortMeetingID,
		shortTaskID,
		task.Status,
		meeting.ID,
	)

	return c.Send(msg)
}

// handleAudio обрабатывает аудиофайлы.
func (tb *TelegramBot) handleAudio(c tele.Context) error {
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	tb.logger.Info("audio file received",
		zap.Int64("telegram_id", c.Sender().ID),
		zap.String("file_name", c.Message().Audio.FileName),
	)

	audioFile := c.Message().Audio.File
	filePath, downloadErr := tb.downloadFile(&audioFile)
	if downloadErr != nil {
		tb.logger.Error("failed to download audio", zap.Error(downloadErr))
		return c.Send("❌ Ошибка загрузки аудиофайла.")
	}
	defer os.Remove(filePath)

	meeting, task, loadErr := tb.httpClient.Load(ctx, userID, filePath)
	if loadErr != nil {
		tb.logger.Error("failed to load audio", zap.Error(loadErr))
		return c.Send("❌ Ошибка создания задачи обработки.")
	}

	shortMeetingID := meeting.ID
	if len(shortMeetingID) > 8 {
		shortMeetingID = shortMeetingID[:8] + "..."
	}
	shortTaskID := task.ID
	if len(shortTaskID) > 8 {
		shortTaskID = shortTaskID[:8] + "..."
	}

	msg := fmt.Sprintf(
		"✅ Аудиофайл загружен\n\n"+
			"🆔 Meeting ID: `%s`\n"+
			"🆔 Task ID: `%s`\n"+
			"📊 Статус: %s\n\n"+
			"Используйте /status %s для проверки прогресса.",
		shortMeetingID,
		shortTaskID,
		task.Status,
		meeting.ID,
	)

	return c.Send(msg)
}

// handleDocument обрабатывает документы.
func (tb *TelegramBot) handleDocument(c tele.Context) error {
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	tb.logger.Info("document received",
		zap.Int64("telegram_id", c.Sender().ID),
		zap.String("file_name", c.Message().Document.FileName),
	)

	docFile := c.Message().Document.File
	filePath, downloadErr := tb.downloadFile(&docFile)
	if downloadErr != nil {
		tb.logger.Error("failed to download document", zap.Error(downloadErr))
		return c.Send("❌ Ошибка загрузки документа.")
	}
	defer os.Remove(filePath)

	meeting, task, loadErr := tb.httpClient.Load(ctx, userID, filePath)
	if loadErr != nil {
		tb.logger.Error("failed to load document", zap.Error(loadErr))
		return c.Send("❌ Ошибка создания задачи обработки.")
	}

	shortMeetingID := meeting.ID
	if len(shortMeetingID) > 8 {
		shortMeetingID = shortMeetingID[:8] + "..."
	}
	shortTaskID := task.ID
	if len(shortTaskID) > 8 {
		shortTaskID = shortTaskID[:8] + "..."
	}

	msg := fmt.Sprintf(
		"✅ Документ загружен\n\n"+
			"🆔 Meeting ID: `%s`\n"+
			"🆔 Task ID: `%s`\n"+
			"📊 Статус: %s\n\n"+
			"Используйте /status %s для проверки прогресса.",
		shortMeetingID,
		shortTaskID,
		task.Status,
		meeting.ID,
	)

	return c.Send(msg)
}

// handleText обрабатывает текстовые сообщения (для вопросов без /).
func (tb *TelegramBot) handleText(c tele.Context) error {
	text := c.Message().Text

	// Если сообщение начинается с /, это команда — пропускаем
	if strings.HasPrefix(text, "/") {
		return nil
	}

	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	answer, chatErr := tb.httpClient.Chat(ctx, userID, nil, text)
	if chatErr != nil {
		tb.logger.Error("failed to chat", zap.Error(chatErr))
		return c.Send("❌ Ошибка получения ответа от LLM.")
	}

	msg := fmt.Sprintf("💬 Вопрос: %s\n\n🤖 Ответ:\n%s", text, answer)
	return c.Send(msg)
}

// downloadFile скачивает файл из Telegram и сохраняет во временный файл.
func (tb *TelegramBot) downloadFile(file *tele.File) (string, error) {
	fileData, err := tb.bot.File(file)
	if err != nil {
		return "", fmt.Errorf("failed to download file from telegram: %w", err)
	}
	defer fileData.Close()

	tmpFile, err := os.CreateTemp("", "telegram_upload_*")
	if err != nil {
		return "", fmt.Errorf("failed to create temp file: %w", err)
	}
	defer tmpFile.Close()

	if _, err := tmpFile.ReadFrom(fileData); err != nil {
		os.Remove(tmpFile.Name())
		return "", fmt.Errorf("failed to write temp file: %w", err)
	}

	return tmpFile.Name(), nil
}
