package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/MartsinovichDanya/pgc_brief/internal/client/http"
	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

var (
	userID     string
	apiURL     string
	httpClient *http.Client
)

func main() {
	rootCmd := &cobra.Command{
		Use:   "pgc_brief",
		Short: "Умный помощник для конспектирования встреч",
		Long:  "CLI-утилита для загрузки, обработки и поиска материалов встреч",
		//nolint:revive // cmd parameter is required by Cobra API
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			// Инициализация HTTP клиента
			httpClient = http.NewClient(apiURL, 30*time.Second)
		},
	}

	// Глобальные флаги
	rootCmd.PersistentFlags().StringVar(&userID, "user-id", "", "ID пользователя (обязательно)")
	rootCmd.PersistentFlags().StringVar(&apiURL, "api-url", "http://localhost:8080", "URL API сервера")

	// Добавление команд
	rootCmd.AddCommand(startCmd())
	rootCmd.AddCommand(loadCmd())
	rootCmd.AddCommand(listCmd())
	rootCmd.AddCommand(statusCmd())
	rootCmd.AddCommand(getCmd())
	rootCmd.AddCommand(findCmd())
	rootCmd.AddCommand(chatCmd())
	rootCmd.AddCommand(retryCmd())
	rootCmd.AddCommand(deleteCmd())
	rootCmd.AddCommand(exportCmd())

	// Выполнение
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

// startCmd создаёт команду start.
func startCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "start",
		Short: "Регистрация пользователя",
		//nolint:revive // cmd parameter is required by Cobra API
		RunE: func(cmd *cobra.Command, args []string) error {
			if userID == "" {
				return fmt.Errorf("flag --user-id is required")
			}

			ctx := context.Background()
			user, err := httpClient.Start(ctx, userID, domain.UserSourceCLI)
			if err != nil {
				return err
			}

			fmt.Printf("✅ Пользователь зарегистрирован\n")
			fmt.Printf("   ID: %s\n", user.ID)
			fmt.Printf("   External ID: %s\n", user.ExternalID)
			fmt.Printf("   Source: %s\n", user.Source)
			return nil
		},
	}
}

// loadCmd создаёт команду load.
func loadCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "load <path>",
		Short: "Загрузка файла для обработки",
		Long:  "Загрузка аудиофайла или тестового файла для обработки. Путь должен указывать на существующий файл.",
		Args:  cobra.ExactArgs(1),
		//nolint:revive // cmd parameter is required by Cobra API
		RunE: func(cmd *cobra.Command, args []string) error {
			if userID == "" {
				return fmt.Errorf("flag --user-id is required")
			}

			filePath := args[0]

			// Проверяем, что файл существует
			fileInfo, err := os.Stat(filePath)
			if err != nil {
				if os.IsNotExist(err) {
					return fmt.Errorf("file not found: %s", filePath)
				}
				return fmt.Errorf("failed to stat file: %w", err)
			}

			if fileInfo.IsDir() {
				return fmt.Errorf("path is a directory, not a file: %s", filePath)
			}

			ctx := context.Background()

			meeting, task, err := httpClient.Load(ctx, userID, filePath)
			if err != nil {
				return err
			}

			fmt.Printf("✅ Файл загружен\n")
			fmt.Printf("   Meeting ID: %s\n", meeting.ID)
			fmt.Printf("   File: %s\n", meeting.FileName)
			fmt.Printf("   Size: %d bytes\n", fileInfo.Size())
			fmt.Printf("   Task ID: %s\n", task.ID)
			fmt.Printf("   Status: %s\n", task.Status)
			fmt.Printf("\nИспользуйте 'status %s' для проверки прогресса обработки\n", meeting.ID)
			return nil
		},
	}
}

// listCmd создаёт команду list.
func listCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "Список встреч",
		//nolint:revive // cmd parameter is required by Cobra API
		RunE: func(cmd *cobra.Command, args []string) error {
			if userID == "" {
				return fmt.Errorf("flag --user-id is required")
			}

			ctx := context.Background()
			meetings, total, err := httpClient.List(ctx, userID)
			if err != nil {
				return err
			}

			if len(meetings) == 0 {
				fmt.Println("📭 Встречи не найдены")
				return nil
			}

			fmt.Printf("📋 Список встреч (всего: %d)\n\n", total)
			fmt.Printf("%-36s | %-20s | %-12s | %s\n", "ID", "Дата", "Статус", "Файл")
			fmt.Println(strings.Repeat("-", 100))

			for _, m := range meetings {
				fmt.Printf("%-36s | %-20s | %-12s | %s\n",
					m.ID,
					m.CreatedAt.Format("2006-01-02 15:04"),
					m.Status,
					m.FileName,
				)
			}
			return nil
		},
	}
}

// exportCmd создаёт команду export.
func exportCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "export <meeting_id> [output_path]",
		Short: "Экспорт транскрипции в файл",
		Long:  "Экспорт транскрипции встречи в текстовый файл. Если output_path не указан, файл сохраняется в текущей директории.",
		Args:  cobra.RangeArgs(1, 2),
		//nolint:revive // cmd parameter is required by Cobra API
		RunE: func(cmd *cobra.Command, args []string) error {
			if userID == "" {
				return fmt.Errorf("flag --user-id is required")
			}

			meetingID := args[0]
			ctx := context.Background()

			// Получаем файл с сервера
			fileContent, fileName, err := httpClient.Export(ctx, userID, meetingID)
			if err != nil {
				return err
			}

			// Определяем путь для сохранения
			outputPath := fileName
			if len(args) > 1 {
				outputPath = args[1]
			}

			// Сохраняем файл локально
			if writeErr := os.WriteFile(outputPath, fileContent, 0o600); writeErr != nil {
				return fmt.Errorf("failed to save file: %w", writeErr)
			}

			fmt.Printf("✅ Транскрипция экспортирована в %s\n", outputPath)
			fmt.Printf("   Размер: %d байт\n", len(fileContent))
			return nil
		},
	}
}

// statusCmd создаёт команду status.
func statusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status <meeting_id>",
		Short: "Статус обработки встречи",
		Args:  cobra.ExactArgs(1),
		//nolint:revive // cmd parameter is required by Cobra API
		RunE: func(cmd *cobra.Command, args []string) error {
			if userID == "" {
				return fmt.Errorf("flag --user-id is required")
			}

			meetingID := args[0]
			ctx := context.Background()

			task, err := httpClient.Status(ctx, userID, meetingID)
			if err != nil {
				return err
			}

			fmt.Printf("📊 Статус обработки\n")
			fmt.Printf("   Meeting ID: %s\n", task.MeetingID)
			fmt.Printf("   Task ID: %s\n", task.ID)
			fmt.Printf("   Status: %s\n", task.Status)
			fmt.Printf("   Created: %s\n", task.CreatedAt.Format("2006-01-02 15:04:05"))
			fmt.Printf("   Updated: %s\n", task.UpdatedAt.Format("2006-01-02 15:04:05"))
			if task.Error != "" {
				fmt.Printf("   Error: %s\n", task.Error)
			}
			return nil
		},
	}
}

// getCmd создаёт команду get.
func getCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get <meeting_id>",
		Short: "Получить транскрипцию встречи",
		Args:  cobra.ExactArgs(1),
		//nolint:revive // cmd parameter is required by Cobra API
		RunE: func(cmd *cobra.Command, args []string) error {
			if userID == "" {
				return fmt.Errorf("flag --user-id is required")
			}

			meetingID := args[0]
			ctx := context.Background()

			result, err := httpClient.GetFull(ctx, userID, meetingID)
			if err != nil {
				return err
			}

			fmt.Printf("📄 Встреча: %s\n", result.Meeting.ID)
			fmt.Printf("📁 Файл: %s\n", result.Meeting.FileName)
			fmt.Printf("📊 Статус: %s\n", result.Meeting.Status)
			fmt.Printf("📅 Создано: %s\n\n", result.Meeting.CreatedAt.Format("2006-01-02 15:04:05"))

			if result.Transcription != nil {
				fmt.Printf("📝 Транскрипция:\n")
				fmt.Printf("%s\n\n", result.Transcription.Text)
			} else {
				fmt.Printf("📝 Транскрипция: ещё не готова\n\n")
			}

			if result.Summary != nil {
				fmt.Printf("📋 Краткая выжимка:\n")
				fmt.Printf("%s\n", result.Summary.Text)
			} else {
				fmt.Printf("📋 Краткая выжимка: ещё не готова\n")
			}

			return nil
		},
	}
}

// findCmd создаёт команду find.
func findCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "find <keyword>",
		Short: "Поиск встреч по ключевому слову",
		Args:  cobra.ExactArgs(1),
		//nolint:revive // cmd parameter is required by Cobra API
		RunE: func(cmd *cobra.Command, args []string) error {
			if userID == "" {
				return fmt.Errorf("flag --user-id is required")
			}

			keyword := args[0]
			ctx := context.Background()

			meetings, err := httpClient.Search(ctx, userID, keyword)
			if err != nil {
				return err
			}

			if len(meetings) == 0 {
				fmt.Printf("🔍 Встречи по запросу '%s' не найдены\n", keyword)
				return nil
			}

			fmt.Printf("🔍 Результаты поиска по '%s' (найдено: %d)\n\n", keyword, len(meetings))
			fmt.Printf("%-36s | %-20s | %-12s | %s\n", "ID", "Дата", "Статус", "Файл")
			fmt.Println(strings.Repeat("-", 100))

			for _, m := range meetings {
				fmt.Printf("%-36s | %-20s | %-12s | %s\n",
					m.ID,
					m.CreatedAt.Format("2006-01-02 15:04"),
					m.Status,
					m.FileName,
				)
			}
			return nil
		},
	}
}

// chatCmd создаёт команду chat.
func chatCmd() *cobra.Command {
	var meetingID string

	cmd := &cobra.Command{
		Use:   "chat <question>",
		Short: "Задать вопрос по материалам встреч",
		Args:  cobra.MinimumNArgs(1),
		//nolint:revive // cmd parameter is required by Cobra API
		RunE: func(cmd *cobra.Command, args []string) error {
			if userID == "" {
				return fmt.Errorf("flag --user-id is required")
			}

			question := strings.Join(args, " ")
			ctx := context.Background()

			var meetingIDPtr *string
			if meetingID != "" {
				meetingIDPtr = &meetingID
			}

			answer, err := httpClient.Chat(ctx, userID, meetingIDPtr, question)
			if err != nil {
				return err
			}

			fmt.Printf("💬 Вопрос: %s\n\n", question)
			fmt.Printf("🤖 Ответ:\n%s\n", answer)
			return nil
		},
	}

	cmd.Flags().StringVar(&meetingID, "meeting-id", "", "ID конкретной встречи (опционально)")
	return cmd
}

// retryCmd создаёт команду retry.
func retryCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "retry <meeting_id>",
		Short: "Повторная обработка встречи",
		Args:  cobra.ExactArgs(1),
		//nolint:revive // cmd parameter is required by Cobra API
		RunE: func(cmd *cobra.Command, args []string) error {
			if userID == "" {
				return fmt.Errorf("flag --user-id is required")
			}

			meetingID := args[0]
			ctx := context.Background()

			task, err := httpClient.Retry(ctx, userID, meetingID)
			if err != nil {
				return err
			}

			fmt.Printf("✅ Задача перезапущена\n")
			fmt.Printf("   Task ID: %s\n", task.ID)
			fmt.Printf("   Status: %s\n", task.Status)
			return nil
		},
	}
}

// deleteCmd создаёт команду delete.
func deleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete <meeting_id>",
		Short: "Удалить встречу",
		Args:  cobra.ExactArgs(1),
		//nolint:revive // cmd parameter is required by Cobra API
		RunE: func(cmd *cobra.Command, args []string) error {
			if userID == "" {
				return fmt.Errorf("flag --user-id is required")
			}

			meetingID := args[0]
			ctx := context.Background()

			if err := httpClient.Delete(ctx, userID, meetingID); err != nil {
				return err
			}

			fmt.Printf("✅ Встреча %s удалена\n", meetingID)
			return nil
		},
	}
}
