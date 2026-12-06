# 📝 pgc_brief — Умный помощник для конспектирования встреч

Backend-сервис для загрузки, обработки, хранения и поиска материалов встреч.
Принимает аудиофайлы, получает текстовую расшифровку, сохраняет результат,
индексирует текст для поиска и позволяет задавать уточняющие вопросы по материалам.

## 🏗️ Архитектура

```
┌──────────────┐     ┌──────────────┐
│   CLI        │     │  Telegram    │
│  (Cobra)     │     │   Bot        │
└──────┬───────┘     └──────┬───────┘
       │                     │
       └──────────┬──────────┘
                  │ HTTP API
                  ▼
┌─────────────────────────────────┐
│         HTTP Server             │
│     (chi router + handlers)     │
└──────────────┬──────────────────┘
               │
               ▼
┌─────────────────────────────────┐
│      Command Dispatcher         │
│    (internal/handler)           │
└──────────────┬──────────────────┘
               │
       ┌───────┴───────┐
       ▼               ▼
┌─────────────┐ ┌─────────────────┐
│   Service   │ │  Worker Pool    │
│   Layer     │ │ (goroutines +   │
│             │ │   channels)     │
└──────┬──────┘ └────────┬────────┘
       │                 │
       ▼                 ▼
┌─────────────┐ ┌─────────────────┐
│ Repository  │ │  Speech Client  │
│  (sqlx +    │ │  LLM Client     │
│ PostgreSQL) │ │  (interfaces)   │
└─────────────┘ └─────────────────┘
```

### Разделение слоёв

| Слой | Пакет | Ответственность |
|------|-------|-----------------|
| Интерфейс | `cmd/cli`, `cmd/bot` | Приём команд от пользователя |
| HTTP API | `internal/api/http` | REST endpoints, middleware |
| Обработка команд | `internal/handler` | Command Dispatcher |
| Бизнес-логика | `internal/service` | UserService, MeetingService, ProcessingService, ChatService |
| Работа с БД | `internal/repository` | Интерфейсы + PostgreSQL-реализации (sqlx) |
| Speech-клиент | `internal/speech` | Интерфейс + mock/salutespeech/local |
| LLM-клиент | `internal/llm` | Интерфейс + mock/gigachat/ollama |
| Фоновая обработка | `internal/worker` | Worker pool, graceful shutdown |
| Конфигурация | `internal/config` | YAML + переменные окружения (viper) |

### Ключевые архитектурные решения

- **Speech и LLM через интерфейсы** — бизнес-логика не зависит от конкретного API, замена через конфигурацию
- **Worker pool на goroutines + channels** — идиоматичный Go, ограничение параллелизма без внешних очередей
- **HTTP API** — сервер и клиенты (CLI, бот) разделены, сервер работает постоянно
- **Command Dispatcher** — единая точка обработки команд для всех интерфейсов
- **sqlx вместо ORM** — полный контроль над SQL, высокая производительность

## 🚀 Быстрый старт

### Предварительные требования

- Go 1.26+
- PostgreSQL 16+
- Docker (опционально)

### 1. Клонирование и установка зависимостей

```bash
git clone <repo-url>
cd pgc_brief
go mod download
```

### 2. Конфигурация

Скопируйте пример конфигурации:

```bash
cp configs/config.example.yaml configs/config.yaml
```

Отредактируйте `configs/config.yaml`:

```yaml
database:
  host: localhost
  port: 5432
  name: pgc_brief
  user: postgres
  password: postgres

speech:
  provider: mock  # mock | salutespeech | local

llm:
  provider: mock  # mock | gigachat | ollama
  ollama:
    base_url: "http://localhost:11434"
    model: "llama3"

telegram:
  token: "YOUR_BOT_TOKEN"  # от @BotFather
```

### 3. Запуск PostgreSQL

```bash
docker run -d --name pgc_postgres \
  -e POSTGRES_DB=pgc_brief \
  -e POSTGRES_USER=postgres \
  -e POSTGRES_PASSWORD=postgres \
  -p 5432:5432 \
  postgres:16
```

### 4. Применение миграций

```bash
goose -dir migrations postgres "host=localhost port=5432 dbname=pgc_brief user=postgres password=postgres sslmode=disable" up
```

### 5. Сборка и запуск

```bash
# Сборка
go build -o bin/app.exe ./cmd/app
go build -o bin/cli.exe ./cmd/cli
go build -o bin/bot.exe ./cmd/bot

# Терминал 1: Запуск сервера
./bin/app.exe

# Терминал 2: CLI
./bin/cli.exe start --user-id user1
./bin/cli.exe load meeting.mp3 --user-id user1
./bin/cli.exe list --user-id user1

# Терминал 3: Telegram-бот (опционально)
./bin/bot.exe
```

## 📋 Команды CLI

| Команда | Описание |
|---------|----------|
| `start [--user-id <id>]` | Регистрация пользователя |
| `load <path> [--user-id <id>]` | Загрузка файла для обработки |
| `list [--user-id <id>]` | Список встреч |
| `status <id> [--user-id <id>]` | Статус обработки |
| `get <id> [--user-id <id>]` | Транскрипция и выжимка |
| `find <keyword> [--user-id <id>]` | Поиск по ключевому слову |
| `chat <text> [--meeting-id <id>] [--user-id <id>]` | Вопрос к LLM |
| `retry <id> [--user-id <id>]` | Повторная обработка (только для failed) |
| `delete <id> [--user-id <id>]` | Удаление встречи |

## 🤖 Telegram-бот

Команды: `/start`, `/list`, `/status`, `/get`, `/find`, `/chat`, `/retry`, `/delete`

Поддерживает загрузку голосовых сообщений, аудиофайлов и документов.

## 🗄️ Модель данных

```
users
├── id (UUID, PK)
├── external_id (TEXT)
├── source (TEXT) — "cli" | "telegram"
└── created_at

meetings
├── id (UUID, PK)
├── user_id (UUID, FK → users)
├── file_name (TEXT)
├── status (TEXT)
├── created_at
└── updated_at

processing_tasks
├── id (UUID, PK)
├── meeting_id (UUID, FK → meetings)
├── status (TEXT) — created|processing|transcribed|summarized|completed|failed
├── error (TEXT)
├── created_at
└── updated_at

transcriptions
├── id (UUID, PK)
├── meeting_id (UUID, FK → meetings, UNIQUE)
├── text (TEXT)
└── created_at

summaries
├── id (UUID, PK)
├── meeting_id (UUID, FK → meetings, UNIQUE)
├── text (TEXT)
└── created_at

chat_messages
├── id (UUID, PK)
├── meeting_id (UUID, FK → meetings, nullable)
├── user_id (UUID, FK → users)
├── question (TEXT)
├── answer (TEXT)
└── created_at
```

### Индексы

- `idx_meetings_user_id` — список встреч пользователя
- `idx_meetings_status` — фильтрация по статусу
- `idx_processing_tasks_status` — выборка задач для воркера
- `idx_processing_tasks_meeting_id` — связь с встречей
- `idx_transcriptions_meeting_id` — поиск транскрипции
- `idx_summaries_meeting_id` — поиск выжимки
- `idx_chat_messages_meeting_id` — история чата по встрече
- `idx_chat_messages_user_id` — история чата пользователя

## 🧪 Тестирование

```bash
# Unit-тесты
go test -v ./internal/service/...

# Интеграционные тесты (требует Docker)
go test -v ./internal/repository/postgres/...

# Worker pool тесты
go test -v ./internal/worker/...

# Все тесты с race detection (требует CGO/GCC)
CGO_ENABLED=1 go test -race ./...

# Покрытие кода
go test -coverprofile coverage.out ./...
go tool cover -html coverage.out -o coverage.html
```

## 🔌 Провайдеры

### Speech-клиент

| Провайдер | Конфиг | Статус |
|-----------|--------|--------|
| `mock` | `speech.provider: mock` | ✅ Рабочий |
| `salutespeech` | `speech.provider: salutespeech` | 🔸 Заготовка |
| `local` (Whisper/Vosk) | `speech.provider: local` | 🔸 Заготовка |

### LLM-клиент

| Провайдер | Конфиг | Статус |
|-----------|--------|--------|
| `mock` | `llm.provider: mock` | ✅ Рабочий |
| `ollama` | `llm.provider: ollama` | ✅ Рабочий |
| `gigachat` | `llm.provider: gigachat` | 🔸 Заготовка |

Переключение через `configs/config.yaml` без изменения кода.

## 📁 Структура проекта

```
pgc_brief/
├── cmd/
│   ├── app/          — HTTP сервер + worker pool
│   ├── cli/          — CLI-утилита
│   └── bot/          — Telegram-бот
├── internal/
│   ├── api/http/     — REST API (chi)
│   ├── app/          — Dependency injection
│   ├── bot/          — Telegram-бот (telebot.v3)
│   ├── client/http/  — HTTP клиент
│   ├── config/       — Конфигурация (viper)
│   ├── domain/       — Доменные модели
│   ├── handler/      — Command dispatcher
│   ├── llm/          — LLM-клиенты (mock/ollama/gigachat)
│   ├── logger/       — Zap + маскирование секретов
│   ├── repository/   — Репозитории (sqlx + PostgreSQL)
│   ├── service/      — Бизнес-логика
│   ├── speech/       — Speech-клиенты (mock/salutespeech/local)
│   └── worker/       — Worker pool
├── migrations/       — SQL-миграции (goose)
├── configs/          — Конфигурация
├── Dockerfile
├── docker-compose.yml
├── Makefile
└── README.md
```

## 🔒 Безопасность

- Все запросы фильтруются по `user_id` — пользователь видит только свои встречи
- Проверка прав доступа на уровне сервиса
- Интеграционные тесты на разграничение данных
- Секреты маскируются в логах

## ⚡ Асинхронная обработка

- Worker pool с ограничением параллелизма (`worker.max_concurrent`)
- Канал задач с буфером (`worker.queue_size`)
- Graceful shutdown с ожиданием завершения задач
- Восстановление незавершённых задач после перезапуска
- Статусы: created → processing → transcribed → summarized → completed/failed

## 🐳 Docker

```bash
# Запуск всех сервисов
docker-compose up -d

# Остановка
docker-compose down

# Пересборка
docker-compose build
```

## 📝 Известные ограничения и направления развития

- Полнотекстовый поиск PostgreSQL (tsvector) вместо ILIKE
- Реальная интеграция с SaluteSpeech API (при наличии доступа)
- Реальная интеграция с GigaChat API (при наличии доступа)
- Локальное распознавание речи (Whisper/Vosk)
- Аутентификация и авторизация (JWT)
- Rate limiting для API
- Метрики и tracing (Prometheus, Jaeger)
- Экспорт транскрипции в файл
