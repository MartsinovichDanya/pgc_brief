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
	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

const meetingsPerPage = 5

const (
	menuBtnList   = "📋 Мои встречи"
	menuBtnUpload = "📤 Загрузить запись"
	menuBtnSearch = "🔍 Поиск"
	menuBtnChat   = "💬 Спросить AI"
	menuBtnHelp   = "ℹ️ Помощь"
)

const (
	cbListPage    = "m_pg"
	cbViewMeeting = "m_vw"
	cbStatus      = "m_st"
	cbSummary     = "m_sm"
	cbTranscript  = "m_tr"
	cbAskMeeting  = "m_ak"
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
	modeChatMeeting
	modeRename
)

type userState struct {
	mode            inputMode
	targetMeetingID string
}

type cachedToken struct {
	token     string
	userID    string
	expiresAt time.Time
}

// TelegramBot — Telegram-бот для взаимодействия с системой.
type TelegramBot struct {
	bot        *tele.Bot
	httpClient *httpclient.Client
	logger     *zap.Logger

	mainMenu *tele.ReplyMarkup

	mu     sync.RWMutex
	states map[int64]userState

	tokenMu    sync.RWMutex
	userTokens map[int64]cachedToken
}

// NewTelegramBot создаёт новый Telegram-бот.
func NewTelegramBot(token, apiURL, serviceSecret string, logger *zap.Logger) (*TelegramBot, error) {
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

	httpCl := httpclient.NewClient(apiURL, 60*time.Second).WithBotSecret(serviceSecret)

	return &TelegramBot{
		bot:        b,
		httpClient: httpCl,
		logger:     logger,
		mainMenu:   menu,
		states:     make(map[int64]userState),
		userTokens: make(map[int64]cachedToken),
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

func (tb *TelegramBot) getAuthClient(ctx context.Context, telegramID int64) (*httpclient.Client, string, error) {
	tb.tokenMu.RLock()
	cached, ok := tb.userTokens[telegramID]
	tb.tokenMu.RUnlock()

	if ok && time.Now().UTC().Add(time.Minute).Before(cached.expiresAt) {
		return tb.httpClient.WithToken(cached.token), cached.userID, nil
	}

	externalID := fmt.Sprintf("tg_%d", telegramID)
	authResp, err := tb.httpClient.AuthTelegram(ctx, externalID)
	if err != nil {
		return nil, "", fmt.Errorf("failed to authenticate telegram user: %w", err)
	}

	var userID string
	if authResp.User != nil {
		userID = authResp.User.ID
	}

	tb.tokenMu.Lock()
	tb.userTokens[telegramID] = cachedToken{
		token:     authResp.Token,
		userID:    userID,
		expiresAt: authResp.ExpiresAt,
	}
	tb.tokenMu.Unlock()

	return tb.httpClient.WithToken(authResp.Token), userID, nil
}

func (tb *TelegramBot) registerHandlers() {
	tb.bot.Handle("/start", tb.handleStart)
	tb.bot.Handle("/help", tb.handleHelp)
	tb.bot.Handle("/list", tb.handleList)
	tb.bot.Handle("/status", tb.handleStatus)
	tb.bot.Handle("/get", tb.handleGet)
	tb.bot.Handle("/find", tb.handleFind)
	tb.bot.Handle("/chat", tb.handleChat)
	tb.bot.Handle("/retry", tb.handleRetry)
	tb.bot.Handle("/delete", tb.handleDelete)

	tb.bot.Handle(menuBtnList, tb.handleList)
	tb.bot.Handle(menuBtnUpload, tb.handleUploadPrompt)
	tb.bot.Handle(menuBtnSearch, tb.handleSearchPrompt)
	tb.bot.Handle(menuBtnChat, tb.handleChatPrompt)
	tb.bot.Handle(menuBtnHelp, tb.handleHelp)

	tb.bot.Handle(&tele.Btn{Unique: cbListPage}, tb.handleCallbackListPage)
	tb.bot.Handle(&tele.Btn{Unique: cbViewMeeting}, tb.handleCallbackViewMeeting)
	tb.bot.Handle(&tele.Btn{Unique: cbStatus}, tb.handleCallbackStatus)
	tb.bot.Handle(&tele.Btn{Unique: cbSummary}, tb.handleCallbackSummary)
	tb.bot.Handle(&tele.Btn{Unique: cbTranscript}, tb.handleCallbackTranscript)
	tb.bot.Handle(&tele.Btn{Unique: cbAskMeeting}, tb.handleCallbackAskMeeting)
	tb.bot.Handle(&tele.Btn{Unique: cbRename}, tb.handleCallbackRename)
	tb.bot.Handle(&tele.Btn{Unique: cbRetry}, tb.handleCallbackRetry)
	tb.bot.Handle(&tele.Btn{Unique: cbDeleteAsk}, tb.handleCallbackDeleteAsk)
	tb.bot.Handle(&tele.Btn{Unique: cbDeleteYes}, tb.handleCallbackDeleteYes)
	tb.bot.Handle(&tele.Btn{Unique: cbCancelState}, tb.handleCallbackCancelState)

	tb.bot.Handle(tele.OnVoice, tb.handleVoice)
	tb.bot.Handle(tele.OnAudio, tb.handleAudio)
	tb.bot.Handle(tele.OnDocument, tb.handleDocument)
	tb.bot.Handle(tele.OnText, tb.handleText)
}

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

func meetingTitle(m *domain.Meeting) string {
	if m == nil {
		return "Встреча"
	}
	if t := strings.TrimSpace(m.Title); t != "" {
		return t
	}
	if !m.CreatedAt.IsZero() {
		return fmt.Sprintf("Встреча от %s", m.CreatedAt.Format("02.01 15:04"))
	}
	return "Встреча без названия"
}

// --- Меню и команды ---

func (tb *TelegramBot) handleStart(c tele.Context) error {
	tb.clearState(c.Sender().ID)

	ctx := context.Background()
	_, userID, err := tb.getAuthClient(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to start user", zap.Error(err))
		return c.Send("❌ Ошибка регистрации. Попробуйте позже.")
	}

	tb.logger.Info("user registered via telegram",
		zap.String("user_id", userID),
		zap.Int64("telegram_id", c.Sender().ID),
	)

	welcome := "👋 Добро пожаловать в помощник для конспектирования встреч!\n\n" +
		"• 🎤 Отправьте голосовое, аудиофайл или документ — я расшифрую запись и сделаю краткую выжимку.\n" +
		"• ✏️ Добавьте подпись к файлу при отправке, чтобы сразу задать название встречи.\n" +
		"• 📋 Выбирайте встречи кнопками в разделе «Мои встречи».\n" +
		"• 💬 Задавайте вопросы по встречам прямо в чат."

	return c.Send(welcome, tb.mainMenu)
}

func (tb *TelegramBot) handleHelp(c tele.Context) error {
	tb.clearState(c.Sender().ID)

	helpText := "ℹ️ Как пользоваться ботом\n\n" +
		"1️⃣ Загрузите запись\n" +
		"Отправьте голосовое сообщение, аудио или файл. Подпись к сообщению сразу станет названием встречи.\n\n" +
		"2️⃣ Управляйте встречами кнопками\n" +
		"Откройте «📋 Мои встречи», чтобы посмотреть выжимку, полную транскрипцию, задать вопрос по конкретной встрече, переименовать или удалить её.\n\n" +
		"3️⃣ Поиск и общий AI-чат\n" +
		"Нажмите «🔍 Поиск» для поиска по названию и тексту встреч или просто напишите вопрос в чат."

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
	return c.Send("💬 Напишите ваш вопрос по всем встречам:", tb.cancelMarkup())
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
	return tb.runChat(c, nil, strings.Join(args, " "))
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
	return tb.showMeetingCard(c, c.Callback().Data, true)
}

func (tb *TelegramBot) handleCallbackStatus(c tele.Context) error {
	_ = c.Respond(&tele.CallbackResponse{Text: "Обновляю статус..."})
	return tb.showMeetingStatus(c, c.Callback().Data, true)
}

func (tb *TelegramBot) handleCallbackSummary(c tele.Context) error {
	_ = c.Respond()
	meetingID := c.Callback().Data

	ctx := context.Background()
	client, _, err := tb.getAuthClient(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to authenticate user", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	result, getErr := client.GetFull(ctx, meetingID)
	if getErr != nil {
		tb.logger.Error("failed to get meeting summary", zap.Error(getErr))
		return c.Send("❌ Не удалось получить выжимку встречи.")
	}

	title := meetingTitle(result.Meeting)
	if result.Summary == nil || strings.TrimSpace(result.Summary.Text) == "" {
		return c.Send(fmt.Sprintf("📋 Выжимка для «%s» ещё не готова.", title))
	}

	return tb.sendLongText(c, fmt.Sprintf("📋 Краткая выжимка — «%s»:\n\n%s", title, result.Summary.Text))
}

func (tb *TelegramBot) handleCallbackTranscript(c tele.Context) error {
	_ = c.Respond()
	meetingID := c.Callback().Data

	ctx := context.Background()
	client, _, err := tb.getAuthClient(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to authenticate user", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	result, getErr := client.GetFull(ctx, meetingID)
	if getErr != nil {
		tb.logger.Error("failed to get meeting transcript", zap.Error(getErr))
		return c.Send("❌ Не удалось получить транскрипцию встречи.")
	}

	title := meetingTitle(result.Meeting)
	if result.Transcription == nil || strings.TrimSpace(result.Transcription.Text) == "" {
		return c.Send(fmt.Sprintf("📝 Транскрипция для «%s» ещё не готова.", title))
	}

	return tb.sendLongText(c, fmt.Sprintf("📝 Транскрипция — «%s»:\n\n%s", title, result.Transcription.Text))
}

func (tb *TelegramBot) handleCallbackAskMeeting(c tele.Context) error {
	_ = c.Respond()
	meetingID := c.Callback().Data

	ctx := context.Background()
	title := "выбранной встрече"
	if client, _, err := tb.getAuthClient(ctx, c.Sender().ID); err == nil {
		if m, getErr := client.Get(ctx, meetingID); getErr == nil {
			title = "встрече «" + meetingTitle(m) + "»"
		}
	}

	tb.setState(c.Sender().ID, userState{
		mode:            modeChatMeeting,
		targetMeetingID: meetingID,
	})

	return c.Send(fmt.Sprintf("💬 Задайте вопрос по %s:", title), tb.cancelMarkup())
}

func (tb *TelegramBot) handleCallbackRename(c tele.Context) error {
	_ = c.Respond()
	meetingID := c.Callback().Data

	ctx := context.Background()
	title := "выбранной встречи"
	if client, _, err := tb.getAuthClient(ctx, c.Sender().ID); err == nil {
		if m, getErr := client.Get(ctx, meetingID); getErr == nil {
			title = "«" + meetingTitle(m) + "»"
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
	return tb.retryMeeting(c, c.Callback().Data, true)
}

func (tb *TelegramBot) handleCallbackDeleteAsk(c tele.Context) error {
	_ = c.Respond()
	meetingID := c.Callback().Data

	ctx := context.Background()
	title := "эту встречу"
	if client, _, err := tb.getAuthClient(ctx, c.Sender().ID); err == nil {
		if m, getErr := client.Get(ctx, meetingID); getErr == nil {
			title = "«" + meetingTitle(m) + "»"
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
	return tb.deleteMeeting(c, c.Callback().Data, true)
}

func (tb *TelegramBot) handleCallbackCancelState(c tele.Context) error {
	_ = c.Respond(&tele.CallbackResponse{Text: "Отменено"})
	tb.clearState(c.Sender().ID)
	return tb.sendOrEdit(c, "Действие отменено.")
}

// --- Экраны ---

func (tb *TelegramBot) renderMeetingsPage(c tele.Context, page int, edit bool) error {
	ctx := context.Background()
	client, _, err := tb.getAuthClient(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to authenticate user", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	if page < 0 {
		page = 0
	}

	meetings, total, listErr := client.List(ctx, meetingsPerPage, page*meetingsPerPage)
	if listErr != nil {
		tb.logger.Error("failed to list meetings", zap.Error(listErr))
		return c.Send("❌ Ошибка получения списка встреч.")
	}

	if total == 0 {
		msg := "📭 У вас пока нет встреч.\n\nОтправьте голосовое сообщение или аудиофайл, чтобы создать первую встречу."
		if edit {
			return tb.sendOrEdit(c, msg)
		}
		return c.Send(msg, tb.mainMenu)
	}

	totalPages := (total + meetingsPerPage - 1) / meetingsPerPage
	if page >= totalPages {
		page = totalPages - 1
		meetings, total, listErr = client.List(ctx, meetingsPerPage, page*meetingsPerPage)
		if listErr != nil {
			tb.logger.Error("failed to list meetings", zap.Error(listErr))
			return c.Send("❌ Ошибка получения списка встреч.")
		}
	}

	markup := &tele.ReplyMarkup{}
	var rows []tele.Row

	for i := range meetings {
		m := meetings[i]
		title := meetingTitle(&m)
		btnLabel := fmt.Sprintf("%s %s · %s", statusEmoji(m.Status), truncateRunes(title, 32), m.CreatedAt.Format("02.01 15:04"))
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
	client, _, err := tb.getAuthClient(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to authenticate user", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	result, getErr := client.GetFull(ctx, meetingID)
	if getErr != nil {
		tb.logger.Error("failed to get meeting", zap.Error(getErr))
		return c.Send("❌ Не удалось загрузить встречу.")
	}

	m := result.Meeting
	title := meetingTitle(m)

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
		statusEmoji(m.Status), statusLabel(m.Status),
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
	client, _, err := tb.getAuthClient(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to authenticate user", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	task, statusErr := client.Status(ctx, meetingID)
	if statusErr != nil {
		tb.logger.Error("failed to get status", zap.Error(statusErr))
		return c.Send("❌ Не удалось получить статус встречи.")
	}

	title := fmt.Sprintf("Встреча от %s", task.CreatedAt.Format("02.01 15:04"))
	if m, getErr := client.Get(ctx, meetingID); getErr == nil {
		title = meetingTitle(m)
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
	client, _, err := tb.getAuthClient(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to authenticate user", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	task, retryErr := client.Retry(ctx, meetingID)
	if retryErr != nil {
		tb.logger.Error("failed to retry", zap.Error(retryErr))
		return c.Send("❌ Не удалось перезапустить обработку. Проверьте статус встречи.")
	}

	title := fmt.Sprintf("Встреча от %s", task.CreatedAt.Format("02.01 15:04"))
	if m, getErr := client.Get(ctx, meetingID); getErr == nil {
		title = meetingTitle(m)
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
	client, _, err := tb.getAuthClient(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to authenticate user", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	title := "выбранная встреча"
	if m, getErr := client.Get(ctx, meetingID); getErr == nil {
		title = "«" + meetingTitle(m) + "»"
	}

	if deleteErr := client.Delete(ctx, meetingID); deleteErr != nil {
		tb.logger.Error("failed to delete", zap.Error(deleteErr))
		return c.Send("❌ Ошибка удаления встречи.")
	}

	markup := &tele.ReplyMarkup{}
	markup.Inline(
		markup.Row(markup.Data("📋 К списку встреч", cbListPage, "0")),
	)

	msg := fmt.Sprintf("✅ Встреча %s удалена.", title)
	if edit {
		return tb.sendOrEdit(c, msg, markup)
	}
	return c.Send(msg, markup)
}

func (tb *TelegramBot) runSearch(c tele.Context, keyword string) error {
	ctx := context.Background()
	client, _, err := tb.getAuthClient(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to authenticate user", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	meetings, searchErr := client.Search(ctx, keyword)
	if searchErr != nil {
		tb.logger.Error("failed to search meetings", zap.Error(searchErr))
		return c.Send("❌ Ошибка поиска.")
	}

	if len(meetings) == 0 {
		return c.Send(fmt.Sprintf("🔍 По запросу «%s» ничего не найдено.", keyword), tb.mainMenu)
	}

	markup := &tele.ReplyMarkup{}
	var rows []tele.Row
	for i := range meetings {
		m := meetings[i]
		title := meetingTitle(&m)
		btnLabel := fmt.Sprintf("%s %s · %s", statusEmoji(m.Status), truncateRunes(title, 32), m.CreatedAt.Format("02.01 15:04"))
		rows = append(rows, markup.Row(markup.Data(btnLabel, cbViewMeeting, m.ID)))
	}
	markup.Inline(rows...)

	return c.Send(fmt.Sprintf("🔍 Найдено по запросу «%s»: %d\nВыберите встречу:", keyword, len(meetings)), markup)
}

func (tb *TelegramBot) runChat(c tele.Context, meetingID *string, question string) error {
	ctx := context.Background()
	client, _, err := tb.getAuthClient(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to authenticate user", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	answer, chatErr := client.Chat(ctx, meetingID, question)
	if chatErr != nil {
		tb.logger.Error("failed to chat", zap.Error(chatErr))
		return c.Send("❌ Ошибка получения ответа от AI.")
	}

	return tb.sendLongText(c, fmt.Sprintf("💬 Вопрос: %s\n\n🤖 Ответ:\n%s", question, answer))
}

// --- Загрузка медиа ---

func (tb *TelegramBot) handleVoice(c tele.Context) error {
	tb.clearState(c.Sender().ID)

	title := buildTitle(c.Message().Caption, "", "Голосовая встреча")
	fileName := buildUploadFileName(title, "", ".ogg")
	return tb.processMediaUpload(c, &c.Message().Voice.File, fileName, title, "Голосовое сообщение")
}

func (tb *TelegramBot) handleAudio(c tele.Context) error {
	tb.clearState(c.Sender().ID)

	audio := c.Message().Audio
	origTitle := strings.TrimSpace(audio.Title)
	if origTitle == "" {
		origTitle = strings.TrimSuffix(filepath.Base(audio.FileName), filepath.Ext(audio.FileName))
	}

	title := buildTitle(c.Message().Caption, origTitle, "Аудио встреча")
	fileName := buildUploadFileName(title, audio.FileName, ".mp3")
	return tb.processMediaUpload(c, &audio.File, fileName, title, "Аудиофайл")
}

func (tb *TelegramBot) handleDocument(c tele.Context) error {
	tb.clearState(c.Sender().ID)

	doc := c.Message().Document
	origTitle := strings.TrimSuffix(filepath.Base(doc.FileName), filepath.Ext(doc.FileName))

	title := buildTitle(c.Message().Caption, origTitle, "Запись встречи")
	fileName := buildUploadFileName(title, doc.FileName, ".ogg")
	return tb.processMediaUpload(c, &doc.File, fileName, title, "Файл")
}

func (tb *TelegramBot) processMediaUpload(c tele.Context, file *tele.File, desiredFileName, title, sourceLabel string) error {
	ctx := context.Background()
	client, _, err := tb.getAuthClient(ctx, c.Sender().ID)
	if err != nil {
		tb.logger.Error("failed to authenticate user", zap.Error(err))
		return c.Send("❌ Ошибка регистрации пользователя.")
	}

	filePath, downloadErr := tb.downloadFile(file, desiredFileName)
	if downloadErr != nil {
		tb.logger.Error("failed to download file", zap.Error(downloadErr))
		return c.Send("❌ Ошибка загрузки файла.")
	}
	defer os.RemoveAll(filepath.Dir(filePath))

	meeting, task, loadErr := client.LoadWithTitle(ctx, filePath, title)
	if loadErr != nil {
		tb.logger.Error("failed to load file", zap.Error(loadErr))
		return c.Send("❌ Ошибка создания задачи обработки.")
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
		meetingTitle(meeting),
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
		ctx := context.Background()
		client, _, err := tb.getAuthClient(ctx, c.Sender().ID)
		if err != nil {
			tb.logger.Error("failed to authenticate user", zap.Error(err))
			return c.Send("❌ Ошибка регистрации пользователя.")
		}
		if _, renErr := client.Rename(ctx, st.targetMeetingID, text); renErr != nil {
			tb.logger.Error("failed to rename meeting", zap.Error(renErr))
			return c.Send("❌ Не удалось переименовать встречу.")
		}
		return tb.showMeetingCard(c, st.targetMeetingID, false)
	case modeChatMeeting:
		meetingID := st.targetMeetingID
		return tb.runChat(c, &meetingID, text)
	case modeChat:
		return tb.runChat(c, nil, text)
	default:
		return tb.runChat(c, nil, text)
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
			markup.Data("💬 Вопрос по встрече", cbAskMeeting, meetingID),
			markup.Data("🔄 Статус", cbStatus, meetingID),
		),
		markup.Row(
			markup.Data("✏️ Переименовать", cbRename, meetingID),
			markup.Data("🔁 Повторить", cbRetry, meetingID),
		),
		markup.Row(
			markup.Data("🗑 Удалить", cbDeleteAsk, meetingID),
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

	if _, copyErr := outFile.ReadFrom(fileData); copyErr != nil {
		_ = os.RemoveAll(tmpDir)
		return "", fmt.Errorf("failed to write temp file: %w", copyErr)
	}

	return targetPath, nil
}

func buildTitle(caption, origTitle, defaultPrefix string) string {
	if capTrim := strings.TrimSpace(caption); capTrim != "" {
		return capTrim
	}
	if origTrim := strings.TrimSpace(origTitle); origTrim != "" {
		return strings.ReplaceAll(origTrim, "_", " ")
	}
	return fmt.Sprintf("%s %s", defaultPrefix, time.Now().Format("02.01 15:04"))
}

func buildUploadFileName(title, originalName, defaultExt string) string {
	ext := filepath.Ext(originalName)
	if ext == "" {
		ext = defaultExt
	}
	return title + ext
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

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	if maxLen <= 1 {
		return string(r[:maxLen])
	}
	return string(r[:maxLen-1]) + "…"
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
