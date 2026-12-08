# 📝 pgc_brief — Умный помощник для конспектирования встреч

Backend-сервис для загрузки, обработки, хранения и поиска материалов встреч.
Принимает аудиофайлы, получает текстовую расшифровку и краткую выжимку, сохраняет результат,
индексирует текст для поиска и позволяет задавать уточняющие вопросы по материалам через CLI или Telegram-бота.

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
| Интерфейс | `cmd/cli`, `cmd/bot` | Тонкие клиенты: CLI и Telegram-бот |
| HTTP API | `internal/api/http` | REST endpoints, middleware |
| HTTP-клиент | `internal/client/http` | Клиентская библиотека для CLI и бота |
| Обработка команд | `internal/handler` | Command Dispatcher |
| Бизнес-логика | `internal/service` | UserService, MeetingService, ProcessingService, ChatService |
| Работа с БД | `internal/repository` | Интерфейсы + PostgreSQL-реализации (sqlx) и миграции |
| Speech-клиент | `internal/speech` | Интерфейс + mock/salutespeech/local |
| LLM-клиент | `internal/llm` | Интерфейс + mock/gigachat/ollama |
| Фоновая обработка | `internal/worker` | Worker pool, graceful shutdown |
| Конфигурация | `internal/config` | YAML + переменные окружения (viper), отдельный конфиг бота |

### Ключевые архитектурные решения

- **Тонкие клиенты** — CLI и Telegram-бот взаимодействуют с системой только по HTTP API
- **Speech и LLM через интерфейсы** — бизнес-логика не зависит от конкретного API, замена через конфигурацию
- **Worker pool на goroutines + channels** — идиоматичный Go, ограничение параллелизма без внешних очередей
- **Command Dispatcher** — единая точка обработки команд
- **sqlx вместо ORM** — полный контроль над SQL, высокая производительность
- **Автоматические миграции** — встроены в код и применяются сервером при старте

---

## 🚀 Быстрый старт

### Предварительные требования

- Go 1.26+
- PostgreSQL 16+
- Docker и Docker Compose (опционально)

### 1. Клонирование и установка зависимостей

```bash
git clone <repo-url>
cd pgc_brief
go mod download
```

### 2. Конфигурация

Все параметры (как сервера, так и бота) можно задавать через YAML-файл и/или переменные окружения (непустые ENV-переменные имеют более высокий приоритет и переопределяют значения из YAML).

Скопируйте пример конфигурации:

```bash
cp configs/config.example.yaml configs/config.yaml
```

Пример `configs/config.yaml`:

```yaml
server:
  host: 0.0.0.0
  port: 8080

uploads:
  path: ./uploads
  max_size_mb: 100

database:
  host: localhost
  port: 5432
  name: pgc_brief
  user: postgres
  password: postgres
  sslmode: disable

speech:
  provider: mock  # mock | salutespeech | local

llm:
  provider: mock  # mock | gigachat | ollama
  ollama:
    base_url: "http://localhost:11434"
    model: "llama3"

worker:
  max_concurrent: 4
  queue_size: 100

logger:
  level: info
  format: json
```

Для Telegram-бота можно использовать отдельный файл `configs/telegram.yaml` (или секции `telegram` и `logger` в общем `configs/config.yaml`):

```yaml
telegram:
  token: "YOUR_BOT_TOKEN"              # от @BotFather (или TELEGRAM_TOKEN в ENV)
  service_url: "http://localhost:8080" # базовый URL сервера (или TELEGRAM_SERVICE_URL в ENV)

logger:
  level: info
  format: json
```

Основные ENV-переменные (работает любое поле конфига в формате `SECTION_FIELD`):
- Сервер: `SERVER_HOST`, `SERVER_PORT`, `UPLOADS_PATH`, `DATABASE_HOST`, `DATABASE_PORT`, `DATABASE_NAME`, `DATABASE_USER`, `DATABASE_PASSWORD`, `DATABASE_SSLMODE`, `SPEECH_API_KEY`, `LLM_API_KEY`, `LLM_OLLAMA_BASE_URL`, `LOGGER_LEVEL` (или `LOG_LEVEL`), `LOGGER_FORMAT`
- Бот: `CONFIG_PATH` (по умолчанию `configs/config.yaml`; `""` для запуска только через ENV), `TELEGRAM_TOKEN`, `TELEGRAM_SERVICE_URL`, `LOGGER_LEVEL`, `LOGGER_FORMAT`

### 3. Запуск через Docker Compose (рекомендуемый способ)

В проекте используются отдельные образы для сервера (`Dockerfile_app`) и бота (`Dockerfile_bot`). Миграции БД применяются автоматически при старте `app`.

```bash
# Сборка и запуск PostgreSQL, сервера и бота
docker compose up -d --build

# Просмотр логов
docker compose logs -f app bot

# Запуск с локальной LLM (Ollama)
docker compose --profile ollama up -d --build

# Остановка
docker compose down
```

### 4. Локальный запуск без Docker-сборки сервисов

```bash
# 1. Запустить PostgreSQL
docker run -d --name pgc_postgres \
  -e POSTGRES_DB=pgc_brief \
  -e POSTGRES_USER=postgres \
  -e POSTGRES_PASSWORD=postgres \
  -p 5432:5432 \
  postgres:16-alpine

# 2. Собрать бинарники
go build -o bin/app ./cmd/app
go build -o bin/cli ./cmd/cli
go build -o bin/bot ./cmd/bot

# 3. Запустить сервер (сам применит миграции при старте)
./bin/app

# 4. Запустить Telegram-бота (опционально)
CONFIG_PATH=configs/telegram.yaml ./bin/bot
```

*(На Windows используйте расширение `.exe`: `bin/app.exe`, `bin/cli.exe`, `bin/bot.exe`.)*

---

## 💻 Инструкция по использованию CLI

CLI работает как тонкий HTTP-клиент и сохраняет текущую сессию (полученный `UUID` пользователя и `API URL`) локально в `~/.pgc_brief/session.json`. Благодаря этому не нужно передавать `--user-id` в каждой команде.

### Быстрый сценарий

```bash
# 1. Один раз зарегистрироваться (UUID и URL сохранятся в ~/.pgc_brief/session.json)
./bin/cli start danya --api-url http://localhost:8080

# 2. Загрузить запись с названием и дождаться завершения обработки
./bin/cli load ./meeting.mp3 -t "Планерка команды" --wait

# 3. Посмотреть список встреч
./bin/cli list

# 4. Работать со встречей можно по названию, короткому ID (первые символы) или полному UUID
./bin/cli get "Планерка команды"
./bin/cli rename "Планерка команды" "Еженедельный синк"
./bin/cli chat -m "Еженедельный синк" "Какие задачи поставили?"
./bin/cli export "Еженедельный синк" ./summary.txt
```

### Глобальные флаги и ENV

Приоритет определения пользователя и адреса сервера: **Флаг** → **ENV** → **Сессия (`~/.pgc_brief/session.json`)**.

- `-u, --user-id <uuid>` (или ENV `PGC_BRIEF_USER_ID`) — переопределить активного пользователя
- `--api-url <url>` (или ENV `PGC_BRIEF_API_URL`, по умолчанию `http://localhost:8080`) — адрес HTTP API сервера

### Справочник команд CLI

| Команда | Алиасы | Описание |
|---------|--------|----------|
| `start [external_id]` | — | Регистрация/вход и сохранение сессии локально |
| `whoami` | — | Показать активного пользователя и `API URL` |
| `load <path> [-t <title>] [-w]` | — | Загрузка файла; `-t` задаёт название, `-w` (`--wait`) ждёт завершения |
| `list` | `ls` | Список встреч (ID, название, статус, дата) |
| `status <meeting>` | — | Статус обработки (по названию, префиксу ID или UUID) |
| `get <meeting>` | — | Получить выжимку и полную транскрипцию встречи |
| `rename <meeting> <new_title>` | — | Переименовать встречу |
| `find <query...>` | `search` | Поиск встреч по названию и содержанию |
| `chat <question...> [-m <meeting>]` | — | Вопрос к AI по всем встречам или по одной (`-m` / `--meeting-id`) |
| `retry <meeting>` | — | Повторная обработка встречи со статусом `failed` |
| `delete <meeting> [-y]` | `rm` | Удаление встречи (`-y` пропускает подтверждение) |
| `export <meeting> [output_path]` | — | Экспорт транскрипции и выжимки в `.txt` файл |

---

## 🤖 Инструкция по Telegram-боту

Бот ориентирован на управление кнопками и работу с названиями встреч без копирования UUID.

### Начало работы
1. Откройте бота в Telegram и нажмите **Start** (`/start`).
2. Бот автоматически зарегистрирует вас и покажет постоянное нижнее меню:
    - **📋 Мои встречи** — интерактивный список встреч с пагинацией и статусами
    - **📤 Загрузить запись** — подсказка по загрузке аудио/документов
    - **🔍 Поиск** — поиск встреч по названию и тексту
    - **💬 Спросить AI** — вопрос по всем вашим встречам
    - **ℹ️ Помощь** — краткая справка

### Загрузка и названия встреч
- Отправьте **голосовое сообщение**, **аудиофайл** или **документ**.
- Если добавить **подпись к сообщению** (например, `Созвон по релизу`), она сразу станет названием встречи.
- Без подписи название сформируется из имени файла/тегов аудио или даты и времени (`Голосовая встреча 08.12 20:00`).
- После загрузки сразу появятся кнопки: `🔄 Проверить статус`, `📄 Открыть встречу`, `✏️ Переименовать`.

### Карточка встречи
При нажатии на любую встречу в списке открывается карточка с действиями:
- **📋 Выжимка** — краткое содержание встречи
- **📝 Транскрипция** — полный текст (длинные тексты автоматически разбиваются на части)
- **💬 Вопрос по встрече** — задать вопрос AI конкретно по этой встрече
- **🔄 Статус** — обновить текущий статус обработки
- **✏️ Переименовать** — задать новое название (сохраняется на сервере в БД)
- **🔁 Повторить** — перезапустить обработку при ошибке
- **🗑 Удалить** — удалить встречу (с подтверждением)

### Быстрый чат и команды
- Любое обычное текстовое сообщение (вне режимов поиска/переименования) сразу отправляется как вопрос к AI по вашим встречам.
- Также доступны команды: `/start`, `/list`, `/find`, `/chat`, `/help`, `/status`, `/get`, `/retry`, `/delete`.

---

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
├── title (TEXT)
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

### Основные HTTP endpoints

- `POST /api/users/start` — регистрация/получение пользователя
- `POST /api/meetings/load` — загрузка файла (поддерживает опциональное поле `title`)
- `GET /api/meetings` — список встреч пользователя
- `GET /api/meetings/search` — поиск встреч
- `GET /api/meetings/{id}` — информация о встрече
- `PATCH /api/meetings/{id}` — переименование встречи (`{user_id, title}`)
- `GET /api/meetings/{id}/status` — статус обработки
- `GET /api/meetings/{id}/transcription` — полная информация (встреча + транскрипция + выжимка)
- `GET /api/meetings/{id}/export` — экспорт в `.txt`
- `POST /api/meetings/{id}/retry` — повторная обработка
- `DELETE /api/meetings/{id}` — удаление встречи
- `POST /api/chat` — вопрос к LLM
- `GET /api/health` — проверка работоспособности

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

Переключение через `configs/config.yaml` или переменные окружения без изменения кода.

## 📁 Структура проекта

```
pgc_brief/
├── cmd/
│   ├── app/            — HTTP сервер + worker pool + миграции
│   ├── cli/            — CLI-утилита (тонкий клиент)
│   └── bot/            — Telegram-бот (тонкий клиент)
├── internal/
│   ├── api/http/       — REST API (chi)
│   ├── app/            — Dependency injection
│   ├── bot/            — Telegram-бот (telebot.v3)
│   ├── client/http/    — HTTP клиент
│   ├── config/         — Конфигурация (config.go + telegram.go, viper)
│   ├── domain/         — Доменные модели
│   ├── handler/        — Command dispatcher
│   ├── llm/            — LLM-клиенты (mock/ollama/gigachat)
│   ├── logger/         — Zap + маскирование секретов
│   ├── repository/
│   │   └── postgres/   — Репозитории (sqlx + PostgreSQL) и SQL-миграции (goose)
│   ├── service/        — Бизнес-логика
│   ├── speech/         — Speech-клиенты (mock/salutespeech/local)
│   └── worker/         — Worker pool
├── configs/            — Конфигурация (config.yaml, telegram.yaml)
├── Dockerfile_app      — Образ сервера
├── Dockerfile_bot      — Образ Telegram-бота
├── docker-compose.yml
└── README.md
```

## 🔒 Безопасность

- Все запросы фильтруются по `user_id` — пользователь видит только свои встречи
- Проверка прав доступа на уровне сервиса и репозитория
- Непривилегированный пользователь (`appuser`) в Docker-контейнерах
- Интеграционные тесты на разграничение данных
- Секреты маскируются в логах

## ⚡ Асинхронная обработка

- Worker pool с ограничением параллелизма (`worker.max_concurrent`)
- Канал задач с буфером (`worker.queue_size`)
- Graceful shutdown с ожиданием завершения задач
- Восстановление незавершённых задач после перезапуска
- Статусы: `created` → `processing` → `transcribed` → `summarized` → `completed` / `failed`

## 📝 Направления развития

- Реальная интеграция с SaluteSpeech API (при наличии доступа)
- Реальная интеграция с GigaChat API (при наличии доступа)
- Локальное распознавание речи (Whisper/Vosk)
- Аутентификация и авторизация (JWT)
- Rate limiting для API
- Метрики и tracing (Prometheus, Jaeger)
