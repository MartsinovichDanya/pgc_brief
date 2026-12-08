package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	httpclient "github.com/MartsinovichDanya/pgc_brief/internal/client/http"
	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

const defaultAPIURL = "http://localhost:8080"

var (
	flagUserID string
	flagAPIURL string

	activeUserID string
	activeAPIURL string
	httpClient   *httpclient.Client
)

type cliSession struct {
	UserID     string `json:"user_id"`
	ExternalID string `json:"external_id,omitempty"`
	APIURL     string `json:"api_url"`
}

func main() {
	if err := run(); err != nil {
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	rootCmd := &cobra.Command{
		Use:          "pgc_brief",
		Short:        "Умный помощник для конспектирования встреч",
		Long:         "Тонкий CLI-клиент для загрузки, обработки, переименования и поиска материалов встреч.",
		SilenceUsage: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			sess, _ := loadSession()

			// Разрешаем API URL: флаг -> ENV -> сохранённая сессия -> дефолт
			activeAPIURL = defaultAPIURL
			if sess != nil && sess.APIURL != "" {
				activeAPIURL = sess.APIURL
			}
			if envURL := strings.TrimSpace(os.Getenv("PGC_BRIEF_API_URL")); envURL != "" {
				activeAPIURL = envURL
			}
			if cmd.Flags().Changed("api-url") {
				activeAPIURL = flagAPIURL
			}
			activeAPIURL = strings.TrimRight(activeAPIURL, "/")

			// Разрешаем User ID: флаг -> ENV -> сохранённая сессия
			if sess != nil && sess.UserID != "" {
				activeUserID = sess.UserID
			}
			if envUser := strings.TrimSpace(os.Getenv("PGC_BRIEF_USER_ID")); envUser != "" {
				activeUserID = envUser
			}
			if cmd.Flags().Changed("user-id") {
				activeUserID = flagUserID
			}

			httpClient = httpclient.NewClient(activeAPIURL, 120*time.Second)
			return nil
		},
	}

	rootCmd.PersistentFlags().StringVarP(&flagUserID, "user-id", "u", "", "ID пользователя (или переменная PGC_BRIEF_USER_ID)")
	rootCmd.PersistentFlags().StringVar(&flagAPIURL, "api-url", defaultAPIURL, "URL API сервера (или переменная PGC_BRIEF_API_URL)")

	rootCmd.AddCommand(
		startCmd(),
		whoamiCmd(),
		loadCmd(),
		listCmd(),
		statusCmd(),
		getCmd(),
		renameCmd(),
		findCmd(),
		chatCmd(),
		retryCmd(),
		deleteCmd(),
		exportCmd(),
	)

	return rootCmd.ExecuteContext(ctx)
}

func requireUserID() (string, error) {
	if activeUserID == "" {
		return "", fmt.Errorf("пользователь не задан: выполните 'pgc_brief start <ваш_id>' или передайте --user-id")
	}
	return activeUserID, nil
}

// startCmd регистрирует пользователя и сохраняет сессию локально.
func startCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "start [external_id]",
		Short: "Регистрация пользователя и сохранение локальной сессии",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			extID := activeUserID
			if len(args) == 1 {
				extID = strings.TrimSpace(args[0])
			}
			if extID == "" {
				return fmt.Errorf("укажите идентификатор: pgc_brief start <name> или --user-id <name>")
			}

			user, err := httpClient.Start(cmd.Context(), extID, domain.UserSourceCLI)
			if err != nil {
				return err
			}

			if saveErr := saveSession(&cliSession{
				UserID:     user.ID,
				ExternalID: user.ExternalID,
				APIURL:     activeAPIURL,
			}); saveErr != nil {
				fmt.Fprintf(os.Stderr, "⚠️ Не удалось сохранить сессию локально: %v\n", saveErr)
			}

			fmt.Printf("✅ Пользователь зарегистрирован (сессия сохранена)\n")
			fmt.Printf("   UUID:        %s\n", user.ID)
			fmt.Printf("   External ID: %s\n", user.ExternalID)
			fmt.Printf("   API URL:     %s\n", activeAPIURL)
			fmt.Printf("\nТеперь команды можно вызывать без --user-id.\n")
			return nil
		},
	}
}

// whoamiCmd показывает текущую активную сессию.
func whoamiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Показать активного пользователя и API URL",
		RunE: func(_ *cobra.Command, _ []string) error {
			sess, err := loadSession()
			fmt.Printf("API URL: %s\n", activeAPIURL)
			if activeUserID == "" {
				fmt.Println("User ID: не задан (выполните 'pgc_brief start <name>')")
				return nil
			}
			fmt.Printf("User ID: %s\n", activeUserID)
			if err == nil && sess != nil && sess.ExternalID != "" && sess.UserID == activeUserID {
				fmt.Printf("Login:   %s\n", sess.ExternalID)
			}
			return nil
		},
	}
}

// loadCmd загружает аудио/текст и при --wait ждёт завершения обработки.
func loadCmd() *cobra.Command {
	var title string
	var wait bool

	cmd := &cobra.Command{
		Use:   "load <path>",
		Short: "Загрузка файла для обработки",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			uid, err := requireUserID()
			if err != nil {
				return err
			}

			filePath := args[0]
			fileInfo, err := os.Stat(filePath)
			if err != nil {
				if os.IsNotExist(err) {
					return fmt.Errorf("файл не найден: %s", filePath)
				}
				return fmt.Errorf("ошибка чтения файла: %w", err)
			}
			if fileInfo.IsDir() {
				return fmt.Errorf("указана директория, а не файл: %s", filePath)
			}

			meeting, task, err := httpClient.LoadWithTitle(cmd.Context(), uid, filePath, title)
			if err != nil {
				return err
			}

			fmt.Printf("✅ Файл загружен (%d байт)\n", fileInfo.Size())
			fmt.Printf("   Название: %s\n", meetingTitle(meeting))
			fmt.Printf("   ID:       %s\n", meeting.ID)
			fmt.Printf("   Статус:   %s\n", task.Status)

			if !wait {
				fmt.Printf("\nПроверить статус: pgc_brief status %s\n", shortID(meeting.ID))
				return nil
			}

			return waitForCompletion(cmd.Context(), uid, meeting)
		},
	}

	cmd.Flags().StringVarP(&title, "title", "t", "", "Название встречи (по умолчанию берётся из имени файла)")
	cmd.Flags().BoolVarP(&wait, "wait", "w", false, "Ожидать завершения обработки")
	return cmd
}

// listCmd выводит список встреч.
func listCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "Список встреч",
		RunE: func(cmd *cobra.Command, _ []string) error {
			uid, err := requireUserID()
			if err != nil {
				return err
			}

			meetings, total, err := httpClient.List(cmd.Context(), uid)
			if err != nil {
				return err
			}

			if len(meetings) == 0 {
				fmt.Println("📭 Встречи не найдены")
				return nil
			}

			fmt.Printf("📋 Список встреч (всего: %d)\n\n", total)
			printMeetingsTable(meetings)
			return nil
		},
	}
}

// statusCmd показывает статус обработки встречи.
func statusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status <meeting>",
		Short: "Статус обработки встречи (ID, короткий ID или название)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			uid, err := requireUserID()
			if err != nil {
				return err
			}

			meetingID, m, err := resolveMeeting(cmd.Context(), uid, args[0])
			if err != nil {
				return err
			}

			task, err := httpClient.Status(cmd.Context(), uid, meetingID)
			if err != nil {
				return err
			}

			title := meetingTitle(m)
			if title == "Встреча без названия" {
				if full, getErr := httpClient.Get(cmd.Context(), uid, meetingID); getErr == nil {
					title = meetingTitle(full)
				}
			}

			fmt.Printf("📊 Статус обработки\n")
			fmt.Printf("   Название:   %s\n", title)
			fmt.Printf("   Meeting ID: %s\n", task.MeetingID)
			fmt.Printf("   Статус:     %s %s\n", statusEmoji(string(task.Status)), task.Status)
			fmt.Printf("   Создано:    %s\n", task.CreatedAt.Format("2006-01-02 15:04:05"))
			fmt.Printf("   Обновлено:  %s\n", task.UpdatedAt.Format("2006-01-02 15:04:05"))
			if task.Error != "" {
				fmt.Printf("   Ошибка:     %s\n", task.Error)
			}
			return nil
		},
	}
}

// getCmd выводит полную информацию о встрече (метаданные, выжимка, транскрипция).
func getCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get <meeting>",
		Short: "Получить выжимку и транскрипцию встречи (ID, короткий ID или название)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			uid, err := requireUserID()
			if err != nil {
				return err
			}

			meetingID, _, err := resolveMeeting(cmd.Context(), uid, args[0])
			if err != nil {
				return err
			}

			result, err := httpClient.GetFull(cmd.Context(), uid, meetingID)
			if err != nil {
				return err
			}

			fmt.Printf("📌 %s\n", meetingTitle(result.Meeting))
			fmt.Printf("🆔 ID:      %s\n", result.Meeting.ID)
			fmt.Printf("📊 Статус:  %s %s\n", statusEmoji(result.Meeting.Status), result.Meeting.Status)
			fmt.Printf("📅 Создано: %s\n\n", result.Meeting.CreatedAt.Format("2006-01-02 15:04:05"))

			if result.Summary != nil && strings.TrimSpace(result.Summary.Text) != "" {
				fmt.Printf("📋 Краткая выжимка:\n%s\n\n", result.Summary.Text)
			} else {
				fmt.Printf("📋 Краткая выжимка: ещё не готова\n\n")
			}

			if result.Transcription != nil && strings.TrimSpace(result.Transcription.Text) != "" {
				fmt.Printf("📝 Транскрипция:\n%s\n", result.Transcription.Text)
			} else {
				fmt.Printf("📝 Транскрипция: ещё не готова\n")
			}

			return nil
		},
	}
}

// renameCmd переименовывает встречу.
func renameCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rename <meeting> <new_title...>",
		Short: "Переименовать встречу",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			uid, err := requireUserID()
			if err != nil {
				return err
			}

			meetingID, _, err := resolveMeeting(cmd.Context(), uid, args[0])
			if err != nil {
				return err
			}

			newTitle := strings.TrimSpace(strings.Join(args[1:], " "))
			updated, err := httpClient.Rename(cmd.Context(), uid, meetingID, newTitle)
			if err != nil {
				return err
			}

			fmt.Printf("✅ Встреча переименована: %s (%s)\n", meetingTitle(updated), shortID(updated.ID))
			return nil
		},
	}
}

// findCmd выполняет поиск встреч по ключевым словам.
func findCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "find <query...>",
		Aliases: []string{"search"},
		Short:   "Поиск встреч по названию и тексту",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			uid, err := requireUserID()
			if err != nil {
				return err
			}

			keyword := strings.Join(args, " ")
			meetings, err := httpClient.Search(cmd.Context(), uid, keyword)
			if err != nil {
				return err
			}

			if len(meetings) == 0 {
				fmt.Printf("🔍 Встречи по запросу '%s' не найдены\n", keyword)
				return nil
			}

			fmt.Printf("🔍 Результаты поиска по '%s' (найдено: %d)\n\n", keyword, len(meetings))
			printMeetingsTable(meetings)
			return nil
		},
	}
}

// chatCmd задаёт вопрос к LLM.
func chatCmd() *cobra.Command {
	var meetingRef string

	cmd := &cobra.Command{
		Use:   "chat <question...>",
		Short: "Задать вопрос по материалам встреч",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			uid, err := requireUserID()
			if err != nil {
				return err
			}

			var meetingIDPtr *string
			if meetingRef != "" {
				id, _, resolveErr := resolveMeeting(cmd.Context(), uid, meetingRef)
				if resolveErr != nil {
					return resolveErr
				}
				meetingIDPtr = &id
			}

			question := strings.Join(args, " ")
			answer, err := httpClient.Chat(cmd.Context(), uid, meetingIDPtr, question)
			if err != nil {
				return err
			}

			fmt.Printf("💬 Вопрос: %s\n\n", question)
			fmt.Printf("🤖 Ответ:\n%s\n", answer)
			return nil
		},
	}

	cmd.Flags().StringVarP(&meetingRef, "meeting-id", "m", "", "Встреча (ID, короткий ID или название)")
	return cmd
}

// retryCmd перезапускает обработку встречи.
func retryCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "retry <meeting>",
		Short: "Повторная обработка встречи",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			uid, err := requireUserID()
			if err != nil {
				return err
			}

			meetingID, m, err := resolveMeeting(cmd.Context(), uid, args[0])
			if err != nil {
				return err
			}

			task, err := httpClient.Retry(cmd.Context(), uid, meetingID)
			if err != nil {
				return err
			}

			fmt.Printf("🔁 Обработка перезапущена: %s\n", meetingTitle(m))
			fmt.Printf("   Статус: %s\n", task.Status)
			return nil
		},
	}
}

// deleteCmd удаляет встречу (с подтверждением, если не указан -y).
func deleteCmd() *cobra.Command {
	var skipConfirm bool

	cmd := &cobra.Command{
		Use:     "delete <meeting>",
		Aliases: []string{"rm"},
		Short:   "Удалить встречу",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			uid, err := requireUserID()
			if err != nil {
				return err
			}

			meetingID, m, err := resolveMeeting(cmd.Context(), uid, args[0])
			if err != nil {
				return err
			}

			title := meetingTitle(m)
			if !skipConfirm {
				fmt.Printf("⚠️ Удалить встречу «%s» (%s)? [y/N]: ", title, shortID(meetingID))
				reader := bufio.NewReader(os.Stdin)
				answer, _ := reader.ReadString('\n')
				answer = strings.ToLower(strings.TrimSpace(answer))
				if answer != "y" && answer != "yes" && answer != "д" && answer != "да" {
					fmt.Println("Отменено.")
					return nil
				}
			}

			if delErr := httpClient.Delete(cmd.Context(), uid, meetingID); delErr != nil {
				return delErr
			}

			fmt.Printf("✅ Встреча «%s» удалена\n", title)
			return nil
		},
	}

	cmd.Flags().BoolVarP(&skipConfirm, "yes", "y", false, "Удалить без подтверждения")
	return cmd
}

// exportCmd экспортирует транскрипцию в файл.
func exportCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "export <meeting> [output_path]",
		Short: "Экспорт транскрипции в текстовый файл",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			uid, err := requireUserID()
			if err != nil {
				return err
			}

			meetingID, _, err := resolveMeeting(cmd.Context(), uid, args[0])
			if err != nil {
				return err
			}

			fileContent, fileName, err := httpClient.Export(cmd.Context(), uid, meetingID)
			if err != nil {
				return err
			}

			outputPath := fileName
			if len(args) > 1 {
				outputPath = args[1]
			}

			if writeErr := os.WriteFile(outputPath, fileContent, 0o600); writeErr != nil {
				return fmt.Errorf("не удалось сохранить файл: %w", writeErr)
			}

			fmt.Printf("✅ Транскрипция экспортирована в %s (%d байт)\n", outputPath, len(fileContent))
			return nil
		},
	}
}

// --- Вспомогательные функции ---

func waitForCompletion(ctx context.Context, uid string, meeting *domain.Meeting) error {
	fmt.Println("⏳ Ожидаю завершения обработки...")
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	lastStatus := ""
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("ожидание прервано (встреча продолжает обрабатываться на сервере)")
		case <-ticker.C:
			task, err := httpClient.Status(ctx, uid, meeting.ID)
			if err != nil {
				return err
			}
			st := string(task.Status)
			if st != lastStatus {
				fmt.Printf("   %s %s\n", statusEmoji(st), st)
				lastStatus = st
			}
			if st == "completed" {
				fmt.Printf("\n✅ Готово! Посмотреть результат: pgc_brief get %s\n", shortID(meeting.ID))
				return nil
			}
			if st == "failed" {
				return fmt.Errorf("обработка завершилась ошибкой: %s", task.Error)
			}
		}
	}
}

// resolveMeeting позволяет передавать полный UUID, короткий префикс ID или название встречи.
func resolveMeeting(ctx context.Context, uid, ref string) (string, *domain.Meeting, error) {
	ref = strings.TrimSpace(ref)
	if isUUID(ref) {
		return ref, nil, nil
	}

	meetings, _, err := httpClient.List(ctx, uid)
	if err != nil {
		return "", nil, err
	}

	refLower := strings.ToLower(ref)
	var matches []*domain.Meeting

	// 1. Точное совпадение по названию
	for i := range meetings {
		if strings.EqualFold(meetingTitle(&meetings[i]), ref) {
			matches = append(matches, &meetings[i])
		}
	}

	// 2. Префикс ID
	if len(matches) == 0 {
		for i := range meetings {
			if strings.HasPrefix(strings.ToLower(meetings[i].ID), refLower) {
				matches = append(matches, &meetings[i])
			}
		}
	}

	// 3. Подстрока в названии
	if len(matches) == 0 {
		for i := range meetings {
			if strings.Contains(strings.ToLower(meetingTitle(&meetings[i])), refLower) {
				matches = append(matches, &meetings[i])
			}
		}
	}

	switch len(matches) {
	case 0:
		return "", nil, fmt.Errorf("встреча %q не найдена", ref)
	case 1:
		return matches[0].ID, matches[0], nil
	default:
		var lines []string
		for _, m := range matches {
			lines = append(lines, fmt.Sprintf("  %s — %s (%s)", shortID(m.ID), meetingTitle(m), m.CreatedAt.Format("02.01 15:04")))
		}
		return "", nil, fmt.Errorf("найдено несколько встреч по %q, уточните ID:\n%s", ref, strings.Join(lines, "\n"))
	}
}

func printMeetingsTable(meetings []domain.Meeting) {
	fmt.Printf("%s | %s | %s | %s\n",
		padRight("ID", 8),
		padRight("Название", 30),
		padRight("Статус", 14),
		"Дата",
	)
	fmt.Println(strings.Repeat("-", 78))

	for i := range meetings {
		m := meetings[i]
		title := truncateRunes(meetingTitle(&m), 30)
		status := statusEmoji(m.Status) + " " + m.Status
		fmt.Printf("%s | %s | %s | %s\n",
			padRight(shortID(m.ID), 8),
			padRight(title, 30),
			padRight(status, 14),
			m.CreatedAt.Format("2006-01-02 15:04"),
		)
	}
}

func meetingTitle(m *domain.Meeting) string {
	if m == nil {
		return "Встреча без названия"
	}
	if t := strings.TrimSpace(m.Title); t != "" {
		return t
	}
	if !m.CreatedAt.IsZero() {
		return fmt.Sprintf("Встреча от %s", m.CreatedAt.Format("02.01 15:04"))
	}
	return "Встреча без названия"
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func isUUID(s string) bool {
	return len(s) == 36 && strings.Count(s, "-") == 4
}

func padRight(s string, width int) string {
	r := []rune(s)
	if len(r) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-len(r))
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

// --- Локальное хранение сессии CLI (~/.pgc_brief/session.json) ---

func sessionFilePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".pgc_brief", "session.json"), nil
}

func loadSession() (*cliSession, error) {
	path, err := sessionFilePath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var sess cliSession
	if unmarshalErr := json.Unmarshal(data, &sess); unmarshalErr != nil {
		return nil, unmarshalErr
	}
	return &sess, nil
}

func saveSession(sess *cliSession) error {
	path, err := sessionFilePath()
	if err != nil {
		return err
	}
	if mkErr := os.MkdirAll(filepath.Dir(path), 0o700); mkErr != nil {
		return mkErr
	}
	data, err := json.MarshalIndent(sess, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
