package bot

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
	tele "gopkg.in/telebot.v3"

	httpclient "github.com/MartsinovichDanya/pgc_brief/internal/client/http"
)

const meetingsPerPage = 5

// Названия кнопок главного нижнего меню.
const (
	menuBtnList   = "📋 Мои встречи"
	menuBtnUpload = "📤 Загрузить запись"
	menuBtnSearch = "🔍 Поиск"
	menuBtnChat   = "💬 Спросить AI"
	menuBtnHelp   = "ℹ️ Помощь"
)

// Уникальные идентификаторы inline-кнопок (короткие, чтобы укладываться в лимит 64 байта callback_data).
const (
	cbListPage    = "m_pg"
	cbViewMeeting = "m_vw"
	cbStatus      = "m_st"
	cbSummary     = "m_sm"
	cbTranscript  = "m_tr"
	cbRename      = "m_rn"
	cbRetry       = "m_rt"
	cbDeleteAsk   = "m_da"
	cbDeleteYes   = "m_dy"
	cbCancelState = "m_cn"
)

type inputMode int

const (
	modeNone inputMode = iota
	modeSearch
	modeChat
	modeRename
)

type userState struct {
	mode            inputMode
	targetMeetingID string
}

// TelegramBot — Telegram-бот для взаимодействия с системой.
type TelegramBot struct {
	bot        *tele.Bot
	httpClient *httpclient.Client
	logger     *zap.Logger

	mainMenu *tele.ReplyMarkup

	mu          sync.RWMutex
	states      map[int64]userState
	customNames map[int64]map[string]string // telegramID -> meetingID -> custom title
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

	menu := &tele.ReplyMarkup{ResizeKeyboard: true}
	menu.Reply(
		menu.Row(menu.Text(menuBtnList), menu.Text(menuBtnUpload)),
		menu.Row(menu.Text(menuBtnSearch), menu.Text(menuBtnChat)),
		menu.Row(menu.Text(menuBtnHelp)),
	)

	httpCl := httpclient.NewClient(apiURL, 60*time.Second)

	return &TelegramBot{
		bot:         b,
		httpClient:  httpCl,
		logger:      logger,
		mainMenu:    menu,
		states:      make(map[int64]userState),
		customNames: make(map[int64]map[string]string),
	}, nil
}

// Start запускает Telegram-бот.
func (tb *TelegramBot) Start() {
	tb.logger.Info("starting telegram bot")

	tb.registerCommands()
	tb.registerHandlers()

	tb.bot.Start()
}

// Stop останавливает Telegram-бот.
func (tb *TelegramBot) Stop() {
	tb.logger.Info("stopping telegram bot")
	tb.bot.Stop()
}

func (tb *TelegramBot) registerCommands() {
	commands := []tele.Command{
		{Text: "start", Description: "Главное меню"},
		{Text: "list", Description: "Список встреч"},
		{Text: "find", Description: "Поиск по встречам"},
		{Text: "chat", Description: "Вопрос к AI-ассистенту"},
		{Text: "help", Description: "Справка"},
	}
	if err := tb.bot.SetCommands(commands); err != nil {
		tb.logger.Warn("failed to set bot commands", zap.Error(err))
	}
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

// registerHandlers регистрирует все обработчики команд, кнопок и медиа.
func (tb *TelegramBot) registerHandlers() {
	// Команды
	tb.bot.Handle("/start", tb.handleStart)
	tb.bot.Handle("/help", tb.handleHelp)
	tb.bot.Handle("/list", tb.handleList)
	tb.bot.Handle("/status", tb.handleStatus)
	tb.bot.Handle("/get", tb.handleGet)
	tb.bot.Handle("/find", tb.handleFind)
	tb.bot.Handle("/chat", tb.handleChat)
	tb.bot.Handle("/retry", tb.handleRetry)
	tb.bot.Handle("/delete", tb.handleDelete)

	// Кнопки главного меню
	tb.bot.Handle(menuBtnList, tb.handleList)
	tb.bot.Handle(menuBtnUpload, tb.handleUploadPrompt)
	tb.bot.Handle(menuBtnSearch, tb.handleSearchPrompt)
	tb.bot.Handle(menuBtnChat, tb.handleChatPrompt)
	tb.bot.Handle(menuBtnHelp, tb.handleHelp)

	// Inline-кнопки
	tb.bot.Handle(&tele.Btn{Unique: cbListPage}, tb.handleCallbackListPage)
	tb.bot.Handle(&tele.Btn{Unique: cbViewMeeting}, tb.handleCallbackViewMeeting)
	tb.bot.Handle(&tele.Btn{Unique: cbStatus}, tb.handleCallbackStatus)
	tb.bot.Handle(&tele.Btn{Unique: cbSummary}, tb.handleCallbackSummary)
	tb.bot.Handle(&tele.Btn{Unique: cbTranscript}, tb.handleCallbackTranscript)
	tb.bot.Handle(&tele.Btn{Unique: cbRename}, tb.handleCallbackRename)
	tb.bot.Handle(&tele.Btn{Unique: cbRetry}, tb.handleCallbackRetry)
	tb.bot.Handle(&tele.Btn{Unique: cbDeleteAsk}, tb.handleCallbackDeleteAsk)
	tb.bot.Handle(&tele.Btn{Unique: cbDeleteYes}, tb.handleCallbackDeleteYes)
	tb.bot.Handle(&tele.Btn{Unique: cbCancelState}, tb.handleCallbackCancelState)

	// Медиа и текст
	tb.bot.Handle(tele.OnVoice, tb.handleVoice)
	tb.bot.Handle(tele.OnAudio, tb.handleAudio)
	tb.bot.Handle(tele.OnDocument, tb.handleDocument)
	tb.bot.Handle(tele.OnText, tb.handleText)
}

// --- Управление состоянием и именами встреч ---

func (tb *TelegramBot) setState(telegramID int64, st userState) {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	tb.states[telegramID] = st
}

func (tb *TelegramBot) popState(telegramID int64) userState {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	st := tb.states[telegramID]
	delete(tb.states, telegramID)
	return st
}

func (tb *TelegramBot) clearState(telegramID int64) {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	delete(tb.states, telegramID)
}

func (tb *TelegramBot) setCustomName(telegramID int64, meetingID, title string) {
	title = strings.TrimSpace(title)
	if title == "" {
		return
	}
	tb.mu.Lock()
	defer tb.mu.Unlock()
	if tb.customNames[telegramID] == nil {
		tb.customNames[telegramID] = make(map[string]string)
	}
	tb.customNames[telegramID][meetingID] = title
}

func (tb *TelegramBot) getCustomName(telegramID int64, meetingID string) (string, bool) {
	tb.mu.RLock()
	defer tb.mu.RUnlock()
	if m, ok := tb.customNames[telegramID]; ok {
		name, exists := m[meetingID]
		return name, exists
	}
	return "", false
}

func (tb *TelegramBot) deleteCustomName(telegramID int64, meetingID string) {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	if m, ok := tb.customNames[telegramID]; ok {
		delete(m, meetingID)
	}
}

func (tb *TelegramBot) meetingTitle(telegramID int64, meetingID, fileName string, createdAt time.Time) string {
	if custom, ok := tb.getCustomName(telegramID, meetingID); ok && custom != "" {
		return custom
	}

	base := filepath.Base(strings.TrimSpace(fileName))
	if base != "" && base != "." && !strings.HasPrefix(base, "telegram_upload_") {
		ext := filepath.Ext(base)
		name := strings.TrimSuffix(base, ext)
		name = strings.ReplaceAll(name, "_", " ")
		name = strings.TrimSpace(name)
		if name != "" {
			return name
		}
	}

	if !createdAt.IsZero() {
		return fmt.Sprintf("Встреча от %s", createdAt.Format("02.01 15:04"))
	}
	return "Встреча без названия"
}

// --- Обработчики меню и команд ---

func (tb *TelegramBot) handleStart(c tele.Context) error {
	tb.clearState(c.Sender().ID)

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

	welcome := "👋 Добро пожаловать в помощник для конспектирования встреч!\n\n" +
		"Что можно делать:\n" +
		"• 🎤 Отправьте голосовое, аудиофайл или документ — я расшифрую запись и сделаю краткую выжимку.\n" +
		"• ✏️ Добавьте подпись к файлу при отправке, чтобы сразу задать название встречи.\n" +
		"• 📋 Выбирайте встречи кнопками в меню «Мои встречи».\n" +
		"• 💬 Задавайте любые вопросы по вашим встречам прямо в чат."

	return c.Send(welcome, tb.mainMenu)
}

func (tb *TelegramBot) handleHelp(c tele.Context) error {
	tb.clearState(c.Sender().ID)

	helpText := "ℹ️ Как пользоваться ботом\n\n" +
		"1️⃣ Загрузите запись\n" +
		"Отправьте голосовое сообщение, аудио или файл. Если добавить подпись к сообщению, она станет названием встречи.\n\n" +
		"2️⃣ Управляйте встречами через кнопки\n" +
		"Нажмите «📋 Мои встречи», чтобы открыть нужную встречу, посмотреть выжимку, полную транскрипцию, переименовать или удалить её.\n\n" +
		"3️⃣ Поиск и вопросы к AI\n" +
		"Нажмите «🔍 Поиск» для поиска по ключевым словам или просто напишите вопрос в чат — бот ответит на основе ваших встреч."

	return c.Send(helpText, tb.mainMenu)
}

func (tb *TelegramBot) handleUploadPrompt(c tele.Context) error {
	tb.clearState(c.Sender().ID)
	return c.Send(
		"📤 Отправьте голосовое сообщение, аудиофайл или документ.\n\n"+
			"💡 Совет: добавьте подпись к сообщению (например, «Планерка с командой»), чтобы встреча сразу получила это название.",
		tb.mainMenu,
	)
}

func (tb *TelegramBot) handleSearchPrompt(c tele.Context) error {
	tb.setState(c.Sender().ID, userState{mode: modeSearch})
	return c.Send("🔍 Введите ключевое слово для поиска по встречам:", tb.cancelMarkup())
}

func (tb *TelegramBot) handleChatPrompt(c tele.Context) error {
	tb.setState(c.Sender().ID, userState{mode: modeChat})
	return c.Send("💬 Напишите ваш вопрос по встречам:", tb.cancelMarkup())
}

func (tb *TelegramBot) handleList(c tele.Context) error {
	tb.clearState(c.Sender().ID)
	return tb.renderMeetingsPage(c, 0, false)
}

func (tb *TelegramBot) handleStatus(c tele.Context) error {
	tb.clearState(c.Sender().ID)
	args := c.Args()
	if len(args) == 0 {
		return tb.renderMeetingsPage(c, 0, false)
	}
	return tb.showMeetingStatus(c, args[0], false)
}

func (tb *TelegramBot) handleGet(c tele.Context) error {
	tb.clearState(c.Sender().ID)
	args := c.Args()
	if len(args) == 0 {
		return tb.renderMeetingsPage(c, 0, false)
	}
	return tb.showMeetingCard(c, args[0], false)
}

func (tb *TelegramBot) handleFind(c tele.Context) error {
	tb.clearState(c.Sender().ID)
	args := c.Args()
	if len(args) == 0 {
		return tb.handleSearchPrompt(c)
	}
	return tb.runSearch(c, strings.Join(args, " "))
}

func (tb *TelegramBot) handleChat(c tele.Context) error {
	tb.clearState(c.Sender().ID)
	args := c.Args()
	if len(args) == 0 {
		return tb.handleChatPrompt(c)
	}
	return tb.runChat(c, strings.Join(args, " "))
}

func (tb *TelegramBot) handleRetry(c tele.Context) error {
	tb.clearState(c.Sender().ID)
	args := c.Args()
	if len(args) == 0 {
		return tb.renderMeetingsPage(c, 0, false)
	}
	return tb.retryMeeting(c, args[0], false)
}

func (tb *TelegramBot) handleDelete(c tele.Context) error {
	tb.clearState(c.Sender().ID)
	args := c.Args()
	if len(args) == 0 {
		return tb.renderMeetingsPage(c, 0, false)
	}
	return tb.deleteMeeting(c, args[0], false)
}

// --- Inline-обработчики ---

func (tb *TelegramBot) handleCallbackListPage(c tele.Context) error {
	_ = c.Respond()
	page, err := strconv.Atoi(c.Callback().Data)
	if err != nil || page < 0 {
		page = 0
	}
	return tb.renderMeetingsPage(c, page, true)
}

func (tb *TelegramBot) handleCallbackViewMeeting(c tele.Context) error {
	_ = c.Respond()
	meetingID := c.Callback().Data
	return tb.showMeetingCard(c, meetingID, true)
}

func (tb *TelegramBot) handleCallbackStatus(c tele.Context) error {
	_ = c.Respond(&tele.CallbackResponse{Text: "Обновляю статус..."})
	meetingID := c.Callback().Data
	return tb.showMeetingStatus(c, meetingID, true)
}

func (tb *TelegramBot) handleCallbackSummary(c tele.Context) error {
	_ = c.Respond()
	meetingID := c.Callback().Data

	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	result, getErr := tb.httpClient.GetFull(ctx, userID, meetingID)
	if getErr != nil {
		tb.logger.Error("failed to get meeting summary", zap.Error(getErr))
		return c.Send("❌ Не удалось получить выжимку встречи.")
	}

	title := tb.meetingTitle(c.Sender().ID, result.Meeting.ID, result.Meeting.FileName, result.Meeting.CreatedAt)
	if result.Summary == nil || strings.TrimSpace(result.Summary.Text) == "" {
		return c.Send(fmt.Sprintf("📋 Выжимка для «%s» ещё не готова.", title))
	}

	return tb.sendLongText(c, fmt.Sprintf("📋 Краткая выжимка — «%s»:\n\n%s", title, result.Summary.Text))
}

func (tb *TelegramBot) handleCallbackTranscript(c tele.Context) error {
	_ = c.Respond()
	meetingID := c.Callback().Data

	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	result, getErr := tb.httpClient.GetFull(ctx, userID, meetingID)
	if getErr != nil {
		tb.logger.Error("failed to get meeting transcript", zap.Error(getErr))
		return c.Send("❌ Не удалось получить транскрипцию встречи.")
	}

	title := tb.meetingTitle(c.Sender().ID, result.Meeting.ID, result.Meeting.FileName, result.Meeting.CreatedAt)
	if result.Transcription == nil || strings.TrimSpace(result.Transcription.Text) == "" {
		return c.Send(fmt.Sprintf("📝 Транскрипция для «%s» ещё не готова.", title))
	}

	return tb.sendLongText(c, fmt.Sprintf("📝 Транскрипция — «%s»:\n\n%s", title, result.Transcription.Text))
}

func (tb *TelegramBot) handleCallbackRename(c tele.Context) error {
	_ = c.Respond()
	meetingID := c.Callback().Data

	ctx := context.Background()
	title := "выбранной встречи"
	if userID, err := tb.getUserUUID(ctx, c.Sender().ID); err == nil {
		if result, getErr := tb.httpClient.GetFull(ctx, userID, meetingID); getErr == nil {
			title = "«" + tb.meetingTitle(c.Sender().ID, result.Meeting.ID, result.Meeting.FileName, result.Meeting.CreatedAt) + "»"
		}
	}

	tb.setState(c.Sender().ID, userState{
		mode:            modeRename,
		targetMeetingID: meetingID,
	})

	return c.Send(fmt.Sprintf("✏️ Введите новое название для %s:", title), tb.cancelMarkup())
}

func (tb *TelegramBot) handleCallbackRetry(c tele.Context) error {
	_ = c.Respond(&tele.CallbackResponse{Text: "Перезапускаю обработку..."})
	meetingID := c.Callback().Data
	return tb.retryMeeting(c, meetingID, true)
}

func (tb *TelegramBot) handleCallbackDeleteAsk(c tele.Context) error {
	_ = c.Respond()
	meetingID := c.Callback().Data

	ctx := context.Background()
	title := "эту встречу"
	if userID, err := tb.getUserUUID(ctx, c.Sender().ID); err == nil {
		if result, getErr := tb.httpClient.GetFull(ctx, userID, meetingID); getErr == nil {
			title = "«" + tb.meetingTitle(c.Sender().ID, result.Meeting.ID, result.Meeting.FileName, result.Meeting.CreatedAt) + "»"
		}
	}

	markup := &tele.ReplyMarkup{}
	markup.Inline(
		markup.Row(
			markup.Data("✅ Да, удалить", cbDeleteYes, meetingID),
			markup.Data("❌ Отмена", cbViewMeeting, meetingID),
		),
	)

	text := fmt.Sprintf("⚠️ Удалить встречу %s?\nЭто действие нельзя отменить.", title)
	return tb.sendOrEdit(c, text, markup)
}

func (tb *TelegramBot) handleCallbackDeleteYes(c tele.Context) error {
	_ = c.Respond(&tele.CallbackResponse{Text: "Удалено"})
	meetingID := c.Callback().Data
	return tb.deleteMeeting(c, meetingID, true)
}

func (tb *TelegramBot) handleCallbackCancelState(c tele.Context) error {
	_ = c.Respond(&tele.CallbackResponse{Text: "Отменено"})
	tb.clearState(c.Sender().ID)
	return tb.sendOrEdit(c, "Действие отменено.")
}

// --- Бизнес-логика экранов ---

func (tb *TelegramBot) renderMeetingsPage(c tele.Context, page int, edit bool) error {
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
		msg := "📭 У вас пока нет встреч.\n\nОтправьте голосовое сообщение или аудиофайл, чтобы создать первую встречу."
		if edit {
			return tb.sendOrEdit(c, msg)
		}
		return c.Send(msg, tb.mainMenu)
	}

	totalPages := (len(meetings) + meetingsPerPage - 1) / meetingsPerPage
	if page >= totalPages {
		page = totalPages - 1
	}
	if page < 0 {
		page = 0
	}

	start := page * meetingsPerPage
	end := start + meetingsPerPage
	if end > len(meetings) {
		end = len(meetings)
	}

	markup := &tele.ReplyMarkup{}
	var rows []tele.Row

	for _, m := range meetings[start:end] {
		title := tb.meetingTitle(c.Sender().ID, m.ID, m.FileName, m.CreatedAt)
		btnLabel := fmt.Sprintf("%s %s · %s", statusEmoji(string(m.Status)), truncateRunes(title, 32), m.CreatedAt.Format("02.01 15:04"))
		rows = append(rows, markup.Row(markup.Data(btnLabel, cbViewMeeting, m.ID)))
	}

	if totalPages > 1 {
		var nav []tele.Btn
		if page > 0 {
			nav = append(nav, markup.Data("⬅️ Назад", cbListPage, strconv.Itoa(page-1)))
		}
		nav = append(nav, markup.Data(fmt.Sprintf("%d / %d", page+1, totalPages), cbListPage, strconv.Itoa(page)))
		if page < totalPages-1 {
			nav = append(nav, markup.Data("Вперёд ➡️", cbListPage, strconv.Itoa(page+1)))
		}
		rows = append(rows, markup.Row(nav...))
	}

	rows = append(rows, markup.Row(markup.Data("🔄 Обновить список", cbListPage, strconv.Itoa(page))))
	markup.Inline(rows...)

	text := fmt.Sprintf("📋 Ваши встречи (всего: %d)\nНажмите на встречу, чтобы открыть её:", total)
	if edit {
		return tb.sendOrEdit(c, text, markup)
	}
	return c.Send(text, markup)
}

func (tb *TelegramBot) showMeetingCard(c tele.Context, meetingID string, edit bool) error {
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	result, getErr := tb.httpClient.GetFull(ctx, userID, meetingID)
	if getErr != nil {
		tb.logger.Error("failed to get meeting", zap.Error(getErr))
		return c.Send("❌ Не удалось загрузить встречу.")
	}

	m := result.Meeting
	title := tb.meetingTitle(c.Sender().ID, m.ID, m.FileName, m.CreatedAt)
	statusStr := string(m.Status)

	summaryReady := "⏳ ещё не готова"
	if result.Summary != nil && strings.TrimSpace(result.Summary.Text) != "" {
		summaryReady = "✅ готова"
	}
	transcriptReady := "⏳ ещё не готова"
	if result.Transcription != nil && strings.TrimSpace(result.Transcription.Text) != "" {
		transcriptReady = "✅ готова"
	}

	text := fmt.Sprintf(
		"📌 %s\n\n"+
			"%s Статус: %s\n"+
			"📅 Дата: %s\n"+
			"📋 Выжимка: %s\n"+
			"📝 Транскрипция: %s",
		title,
		statusEmoji(statusStr), statusLabel(statusStr),
		m.CreatedAt.Format("02.01.2006 15:04"),
		summaryReady,
		transcriptReady,
	)

	markup := tb.meetingCardMarkup(m.ID)
	if edit {
		return tb.sendOrEdit(c, text, markup)
	}
	return c.Send(text, markup)
}

func (tb *TelegramBot) showMeetingStatus(c tele.Context, meetingID string, edit bool) error {
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	task, statusErr := tb.httpClient.Status(ctx, userID, meetingID)
	if statusErr != nil {
		tb.logger.Error("failed to get status", zap.Error(statusErr))
		return c.Send("❌ Не удалось получить статус встречи.")
	}

	title := tb.meetingTitle(c.Sender().ID, meetingID, "", task.CreatedAt)
	if full, getErr := tb.httpClient.GetFull(ctx, userID, meetingID); getErr == nil {
		title = tb.meetingTitle(c.Sender().ID, full.Meeting.ID, full.Meeting.FileName, full.Meeting.CreatedAt)
	}

	statusStr := string(task.Status)
	msg := fmt.Sprintf(
		"📊 Статус обработки\n\n"+
			"📌 Встреча: %s\n"+
			"%s Статус: %s\n"+
			"📅 Создано: %s\n"+
			"🔄 Обновлено: %s",
		title,
		statusEmoji(statusStr),
		statusLabel(statusStr),
		task.CreatedAt.Format("02.01.2006 15:04:05"),
		task.UpdatedAt.Format("02.01.2006 15:04:05"),
	)

	if task.Error != "" {
		msg += fmt.Sprintf("\n\n❌ Ошибка:\n%s", task.Error)
	}

	markup := &tele.ReplyMarkup{}
	markup.Inline(
		markup.Row(
			markup.Data("🔄 Обновить статус", cbStatus, meetingID),
			markup.Data("📄 Открыть встречу", cbViewMeeting, meetingID),
		),
		markup.Row(
			markup.Data("🔁 Повторить обработку", cbRetry, meetingID),
			markup.Data("⬅️ К списку", cbListPage, "0"),
		),
	)

	if edit {
		return tb.sendOrEdit(c, msg, markup)
	}
	return c.Send(msg, markup)
}

func (tb *TelegramBot) retryMeeting(c tele.Context, meetingID string, edit bool) error {
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	task, retryErr := tb.httpClient.Retry(ctx, userID, meetingID)
	if retryErr != nil {
		tb.logger.Error("failed to retry", zap.Error(retryErr))
		return c.Send("❌ Не удалось перезапустить обработку. Проверьте статус встречи.")
	}

	title := tb.meetingTitle(c.Sender().ID, meetingID, "", task.CreatedAt)
	if full, getErr := tb.httpClient.GetFull(ctx, userID, meetingID); getErr == nil {
		title = tb.meetingTitle(c.Sender().ID, full.Meeting.ID, full.Meeting.FileName, full.Meeting.CreatedAt)
	}

	msg := fmt.Sprintf(
		"🔁 Обработка перезапущена\n\n"+
			"📌 Встреча: %s\n"+
			"%s Статус: %s",
		title,
		statusEmoji(string(task.Status)),
		statusLabel(string(task.Status)),
	)

	markup := &tele.ReplyMarkup{}
	markup.Inline(
		markup.Row(
			markup.Data("🔄 Проверить статус", cbStatus, meetingID),
			markup.Data("📄 Открыть встречу", cbViewMeeting, meetingID),
		),
	)

	if edit {
		return tb.sendOrEdit(c, msg, markup)
	}
	return c.Send(msg, markup)
}

func (tb *TelegramBot) deleteMeeting(c tele.Context, meetingID string, edit bool) error {
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	title := tb.meetingTitle(c.Sender().ID, meetingID, "", time.Time{})
	if full, getErr := tb.httpClient.GetFull(ctx, userID, meetingID); getErr == nil {
		title = tb.meetingTitle(c.Sender().ID, full.Meeting.ID, full.Meeting.FileName, full.Meeting.CreatedAt)
	}

	if deleteErr := tb.httpClient.Delete(ctx, userID, meetingID); deleteErr != nil {
		tb.logger.Error("failed to delete", zap.Error(deleteErr))
		return c.Send("❌ Ошибка удаления встречи.")
	}

	tb.deleteCustomName(c.Sender().ID, meetingID)

	markup := &tele.ReplyMarkup{}
	markup.Inline(
		markup.Row(markup.Data("📋 К списку встреч", cbListPage, "0")),
	)

	msg := fmt.Sprintf("✅ Встреча «%s» удалена.", title)
	if edit {
		return tb.sendOrEdit(c, msg, markup)
	}
	return c.Send(msg, markup)
}

func (tb *TelegramBot) runSearch(c tele.Context, keyword string) error {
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
		return c.Send(fmt.Sprintf("🔍 По запросу «%s» ничего не найдено.", keyword), tb.mainMenu)
	}

	markup := &tele.ReplyMarkup{}
	var rows []tele.Row
	for _, m := range meetings {
		title := tb.meetingTitle(c.Sender().ID, m.ID, m.FileName, m.CreatedAt)
		btnLabel := fmt.Sprintf("%s %s · %s", statusEmoji(string(m.Status)), truncateRunes(title, 32), m.CreatedAt.Format("02.01 15:04"))
		rows = append(rows, markup.Row(markup.Data(btnLabel, cbViewMeeting, m.ID)))
	}
	markup.Inline(rows...)

	return c.Send(fmt.Sprintf("🔍 Найдено по запросу «%s»: %d\nВыберите встречу:", keyword, len(meetings)), markup)
}

func (tb *TelegramBot) runChat(c tele.Context, question string) error {
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	answer, chatErr := tb.httpClient.Chat(ctx, userID, nil, question)
	if chatErr != nil {
		tb.logger.Error("failed to chat", zap.Error(chatErr))
		return c.Send("❌ Ошибка получения ответа от AI.")
	}

	return tb.sendLongText(c, fmt.Sprintf("💬 Вопрос: %s\n\n🤖 Ответ:\n%s", question, answer))
}

// --- Загрузка медиа ---

func (tb *TelegramBot) handleVoice(c tele.Context) error {
	tb.clearState(c.Sender().ID)

	tb.logger.Info("voice message received",
		zap.Int64("telegram_id", c.Sender().ID),
		zap.Int("duration", c.Message().Voice.Duration),
	)

	desiredName := buildUploadFileName(c.Message().Caption, "", "Голосовая_встреча", ".ogg")
	return tb.processMediaUpload(c, &c.Message().Voice.File, desiredName, "Голосовое сообщение")
}

func (tb *TelegramBot) handleAudio(c tele.Context) error {
	tb.clearState(c.Sender().ID)

	audio := c.Message().Audio
	tb.logger.Info("audio file received",
		zap.Int64("telegram_id", c.Sender().ID),
		zap.String("file_name", audio.FileName),
	)

	origName := audio.FileName
	if strings.TrimSpace(audio.Title) != "" {
		ext := filepath.Ext(audio.FileName)
		if ext == "" {
			ext = ".mp3"
		}
		origName = audio.Title + ext
	}

	desiredName := buildUploadFileName(c.Message().Caption, origName, "Аудио_встреча", ".mp3")
	return tb.processMediaUpload(c, &audio.File, desiredName, "Аудиофайл")
}

func (tb *TelegramBot) handleDocument(c tele.Context) error {
	tb.clearState(c.Sender().ID)

	doc := c.Message().Document
	tb.logger.Info("document received",
		zap.Int64("telegram_id", c.Sender().ID),
		zap.String("file_name", doc.FileName),
	)

	desiredName := buildUploadFileName(c.Message().Caption, doc.FileName, "Запись_встречи", ".ogg")
	return tb.processMediaUpload(c, &doc.File, desiredName, "Файл")
}

func (tb *TelegramBot) processMediaUpload(c tele.Context, file *tele.File, desiredFileName, sourceLabel string) error {
	ctx := context.Background()
	userID, err := tb.getUserUUID(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to get user UUID", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	filePath, downloadErr := tb.downloadFile(file, desiredFileName)
	if downloadErr != nil {
		tb.logger.Error("failed to download file", zap.Error(downloadErr))
		return c.Send("❌ Ошибка загрузки файла.")
	}
	defer os.RemoveAll(filepath.Dir(filePath))

	meeting, task, loadErr := tb.httpClient.Load(ctx, userID, filePath)
	if loadErr != nil {
		tb.logger.Error("failed to load file", zap.Error(loadErr))
		return c.Send("❌ Ошибка создания задачи обработки.")
	}

	title := tb.meetingTitle(c.Sender().ID, meeting.ID, desiredFileName, time.Now())
	if caption := strings.TrimSpace(c.Message().Caption); caption != "" {
		tb.setCustomName(c.Sender().ID, meeting.ID, caption)
		title = caption
	}

	markup := &tele.ReplyMarkup{}
	markup.Inline(
		markup.Row(
			markup.Data("🔄 Проверить статус", cbStatus, meeting.ID),
			markup.Data("📄 Открыть встречу", cbViewMeeting, meeting.ID),
		),
		markup.Row(
			markup.Data("✏️ Переименовать", cbRename, meeting.ID),
		),
	)

	msg := fmt.Sprintf(
		"✅ %s загружено и отправлено в обработку!\n\n"+
			"📌 Название: %s\n"+
			"%s Статус: %s",
		sourceLabel,
		title,
		statusEmoji(string(task.Status)),
		statusLabel(string(task.Status)),
	)

	return c.Send(msg, markup)
}

// --- Обработка обычного текста и состояний ---

func (tb *TelegramBot) handleText(c tele.Context) error {
	text := strings.TrimSpace(c.Message().Text)
	if text == "" || strings.HasPrefix(text, "/") {
		return nil
	}

	st := tb.popState(c.Sender().ID)
	switch st.mode {
	case modeSearch:
		return tb.runSearch(c, text)
	case modeRename:
		tb.setCustomName(c.Sender().ID, st.targetMeetingID, text)
		return tb.showMeetingCard(c, st.targetMeetingID, false)
	case modeChat:
		return tb.runChat(c, text)
	default:
		return tb.runChat(c, text)
	}
}

// --- Вспомогательные методы ---

func (tb *TelegramBot) meetingCardMarkup(meetingID string) *tele.ReplyMarkup {
	markup := &tele.ReplyMarkup{}
	markup.Inline(
		markup.Row(
			markup.Data("📋 Выжимка", cbSummary, meetingID),
			markup.Data("📝 Транскрипция", cbTranscript, meetingID),
		),
		markup.Row(
			markup.Data("🔄 Статус", cbStatus, meetingID),
			markup.Data("✏️ Переименовать", cbRename, meetingID),
		),
		markup.Row(
			markup.Data("🔁 Повторить", cbRetry, meetingID),
			markup.Data("🗑 Удалить", cbDeleteAsk, meetingID),
		),
		markup.Row(
			markup.Data("⬅️ К списку встреч", cbListPage, "0"),
		),
	)
	return markup
}

func (tb *TelegramBot) cancelMarkup() *tele.ReplyMarkup {
	markup := &tele.ReplyMarkup{}
	markup.Inline(markup.Row(markup.Data("❌ Отмена", cbCancelState)))
	return markup
}

func (tb *TelegramBot) sendOrEdit(c tele.Context, text string, opts ...any) error {
	if c.Callback() != nil {
		err := c.Edit(text, opts...)
		if err == nil {
			return nil
		}
		if strings.Contains(err.Error(), "message is not modified") {
			return nil
		}
	}
	return c.Send(text, opts...)
}

func (tb *TelegramBot) sendLongText(c tele.Context, text string) error {
	const chunkSize = 3800
	runes := []rune(text)
	for len(runes) > 0 {
		end := chunkSize
		if end > len(runes) {
			end = len(runes)
		} else {
			// Стараемся резать по переводу строки, чтобы не разрывать абзац
			for i := end; i > end-400 && i > 0; i-- {
				if runes[i-1] == '\n' {
					end = i
					break
				}
			}
		}

		if err := c.Send(string(runes[:end])); err != nil {
			return err
		}
		runes = runes[end:]
	}
	return nil
}

func (tb *TelegramBot) downloadFile(file *tele.File, desiredFileName string) (string, error) {
	fileData, err := tb.bot.File(file)
	if err != nil {
		return "", fmt.Errorf("failed to download file from telegram: %w", err)
	}
	defer fileData.Close()

	tmpDir, err := os.MkdirTemp("", "tg_upload_*")
	if err != nil {
		return "", fmt.Errorf("failed to create temp dir: %w", err)
	}

	targetPath := filepath.Join(tmpDir, sanitizeFileName(desiredFileName))
	outFile, err := os.Create(targetPath)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", fmt.Errorf("failed to create temp file: %w", err)
	}
	defer outFile.Close()

	if _, err := outFile.ReadFrom(fileData); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", fmt.Errorf("failed to write temp file: %w", err)
	}

	return targetPath, nil
}

func buildUploadFileName(caption, originalName, defaultPrefix, defaultExt string) string {
	ext := filepath.Ext(originalName)
	if ext == "" {
		ext = defaultExt
	}

	if capTrim := strings.TrimSpace(caption); capTrim != "" {
		if filepath.Ext(capTrim) == "" {
			return capTrim + ext
		}
		return capTrim
	}

	if origTrim := strings.TrimSpace(originalName); origTrim != "" {
		if filepath.Ext(origTrim) == "" {
			return origTrim + ext
		}
		return origTrim
	}

	return fmt.Sprintf("%s_%s%s", defaultPrefix, time.Now().Format("02.01_15-04"), ext)
}

func sanitizeFileName(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	replacer := strings.NewReplacer(
		"/", "_",
		"\\", "_",
		":", "-",
		"*", "_",
		"?", "_",
		"\"", "_",
		"<", "_",
		">", "_",
		"|", "_",
	)
	base = replacer.Replace(base)
	base = strings.Trim(base, ". ")
	if base == "" {
		return "recording.ogg"
	}
	return base
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 1 {
		return string(r[:max])
	}
	return string(r[:max-1]) + "…"
}

func statusEmoji(status string) string {
	switch status {
	case "created":
		return "🆕"
	case "processing":
		return "⏳"
	case "transcribed":
		return "📝"
	case "summarized":
		return "📋"
	case "completed":
		return "✅"
	case "failed":
		return "❌"
	default:
		return "❓"
	}
}

func statusLabel(status string) string {
	switch status {
	case "created":
		return "Создана"
	case "processing":
		return "В обработке"
	case "transcribed":
		return "Расшифрована"
	case "summarized":
		return "Сделана выжимка"
	case "completed":
		return "Готово"
	case "failed":
		return "Ошибка"
	default:
		return status
	}
}
