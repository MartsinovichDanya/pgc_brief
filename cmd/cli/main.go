package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/MartsinovichDanya/pgc_brief/internal/app"
	"github.com/MartsinovichDanya/pgc_brief/internal/config"
	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
	"github.com/MartsinovichDanya/pgc_brief/internal/handler"
)

var (
	userID      string
	cfg         *config.Config
	application *app.App
	dispatcher  *handler.Dispatcher
)

func main() {
	// Загрузка конфигурации
	var err error
	cfg, err = config.Load("configs/config.yaml")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: failed to load config: %v\n", err)
		os.Exit(1)
	}

	// Создание приложения
	application, err = app.NewApp(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: failed to create application: %v\n", err)
		os.Exit(1)
	}

	// Запуск приложения
	ctx := context.Background()
	if err := application.Start(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "Error: failed to start application: %v\n", err)
		os.Exit(1)
	}

	// Создание dispatcher
	dispatcher = handler.NewDispatcher(
		application.UserService,
		application.MeetingService,
		application.ProcessingService,
		application.ChatService,
		application.WorkerPool,
	)

	// Запуск CLI
	rootCmd := &cobra.Command{
		Use:   "pgc_brief",
		Short: "Умный помощник для конспектирования встреч",
		Long:  "CLI-утилита для загрузки, обработки и поиска материалов встреч",
	}

	// Глобальный флаг --user-id
	rootCmd.PersistentFlags().StringVar(&userID, "user-id", "", "ID пользователя (обязательно)")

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

	// Выполнение
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}

	// Graceful shutdown
	application.Shutdown()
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
			user, err := dispatcher.HandleStart(ctx, userID, domain.UserSourceCLI)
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
		Args:  cobra.ExactArgs(1),
		//nolint:revive // cmd parameter is required by Cobra API
		RunE: func(cmd *cobra.Command, args []string) error {
			if userID == "" {
				return fmt.Errorf("flag --user-id is required")
			}

			filePath := args[0]
			ctx := context.Background()

			meeting, task, err := dispatcher.HandleLoad(ctx, userID, filePath)
			if err != nil {
				return err
			}

			fmt.Printf("✅ Встреча загружена\n")
			fmt.Printf("   Meeting ID: %s\n", meeting.ID)
			fmt.Printf("   File: %s\n", meeting.FileName)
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
			meetings, total, err := dispatcher.HandleList(ctx, userID, 20, 0)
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

			task, err := dispatcher.HandleStatus(ctx, userID, meetingID)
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
		Short: "Получить информацию о встрече",
		Args:  cobra.ExactArgs(1),
		//nolint:revive // cmd parameter is required by Cobra API
		RunE: func(cmd *cobra.Command, args []string) error {
			if userID == "" {
				return fmt.Errorf("flag --user-id is required")
			}

			meetingID := args[0]
			ctx := context.Background()

			meeting, err := dispatcher.HandleGet(ctx, userID, meetingID)
			if err != nil {
				return err
			}

			fmt.Printf("📄 Информация о встрече\n")
			fmt.Printf("   ID: %s\n", meeting.ID)
			fmt.Printf("   File: %s\n", meeting.FileName)
			fmt.Printf("   Status: %s\n", meeting.Status)
			fmt.Printf("   Created: %s\n", meeting.CreatedAt.Format("2006-01-02 15:04:05"))
			fmt.Printf("   Updated: %s\n", meeting.UpdatedAt.Format("2006-01-02 15:04:05"))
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

			meetings, err := dispatcher.HandleFind(ctx, userID, keyword)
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

			answer, err := dispatcher.HandleChat(ctx, userID, meetingIDPtr, question)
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

			task, err := dispatcher.HandleRetry(ctx, userID, meetingID)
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

			if err := dispatcher.HandleDelete(ctx, userID, meetingID); err != nil {
				return err
			}

			fmt.Printf("✅ Встреча %s удалена\n", meetingID)
			return nil
		},
	}
}
