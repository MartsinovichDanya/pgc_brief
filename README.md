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
                  │ HTTP API (Bearer JWT)
                  ▼
┌─────────────────────────────────┐
│         HTTP Server             │
│  (chi router + auth middleware) │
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
│   Layer     │ │ (DB polling +   │
│             │ │   goroutines)   │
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
| HTTP API | `internal/api/http` | REST endpoints, JWT и logging/recovery middleware |
| Аутентификация | `internal/auth` | Генерация и валидация HS256 JWT токенов |
| HTTP-клиент | `internal/client/http` | Клиентская библиотека для CLI и бота |
| Обработка команд | `internal/handler` | Command Dispatcher |
| Бизнес-логика | `internal/service` | UserService, MeetingService, ProcessingService, ChatService |
| Работа с БД | `internal/repository` | Интерфейсы + PostgreSQL-реализации (sqlx) и миграции |
| Speech-клиент | `internal/speech` | Интерфейс + mock/salutespeech/local |
| LLM-клиент | `internal/llm` | Интерфейс + mock/gigachat/ollama |
| Фоновая обработка | `internal/worker` | Worker pool, поллер задач из PostgreSQL, graceful shutdown |
| Конфигурация | `internal/config` | YAML + переменные окружения (viper), отдельный конфиг бота |

### Ключевые архитектурные решения

- **Тонкие клиенты** — CLI и Telegram-бот взаимодействуют с системой только по HTTP API
- **Аутентификация и модель доверия (JWT)** — защищённые эндпоинты принимают `Authorization: Bearer <JWT>`, `user_id` извлекается только из токена; CLI использует логин/пароль (`bcrypt`), Telegram-бот — сервисный секрет (`X-Bot-Secret`)
- **Speech и LLM через интерфейсы** — бизнес-логика не зависит от конкретного API, замена через конфигурацию
- **Надёжная очередь задач на PostgreSQL** — задачи сохраняются в БД и выбираются поллером через `FOR UPDATE SKIP LOCKED`, канал ограничивает параллелизм без риска потери задач при переполнении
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

auth:
  jwt_secret: "CHANGE_ME_TO_LONG_RANDOM_SECRET"
  token_ttl: "24h"
  bot_secret: "CHANGE_ME_TO_BOT_SERVICE_SECRET"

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
  timeout: "60s"
  salutespeech:
    api_key: ""
    scope: "SALUTE_SPEECH_PERS"
    base_url: "https://smartspeech.sber.ru/rest/v1"
    ca_cert: ""

llm:
  provider: mock  # mock | gigachat | ollama
  timeout: "60s"
  ollama:
    base_url: "http://localhost:11434"
    model: "llama3"
  gigachat:
    api_key: ""
    scope: "GIGACHAT_API_PERS"
    model: "GigaChat"
    base_url: "https://api.giga.chat/v1"
    ca_cert: "./certs/russian_trusted_ca.pem"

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
  token: "YOUR_BOT_TOKEN"                        # от @BotFather (или TELEGRAM_TOKEN в ENV)
  service_url: "http://localhost:8080"           # базовый URL сервера (или TELEGRAM_SERVICE_URL в ENV)
  service_secret: "CHANGE_ME_TO_BOT_SERVICE_SECRET" # должен совпадать с auth.bot_secret на сервере

logger:
  level: info
  format: json
```

Основные ENV-переменные (работает любое поле конфига в формате `SECTION_FIELD`):
- Сервер: `SERVER_HOST`, `SERVER_PORT`, `AUTH_JWT_SECRET` (или `JWT_SECRET`), `AUTH_BOT_SECRET` (или `BOT_SECRET`), `UPLOADS_PATH`, `UPLOADS_MAX_SIZE_MB`, `DATABASE_HOST`, `DATABASE_PORT`, `DATABASE_NAME`, `DATABASE_USER`, `DATABASE_PASSWORD`, `DATABASE_SSLMODE`, `SPEECH_PROVIDER`, `SPEECH_API_KEY` (или `SALUTESPEECH_API_KEY`), `LLM_PROVIDER`, `LLM_API_KEY` (или `GIGACHAT_API_KEY`), `LLM_OLLAMA_BASE_URL`, `LOGGER_LEVEL` (или `LOG_LEVEL`), `LOGGER_FORMAT`
- Бот: `CONFIG_PATH` (по умолчанию `configs/config.yaml`; `""` для запуска только через ENV), `TELEGRAM_TOKEN`, `TELEGRAM_SERVICE_URL`, `TELEGRAM_SERVICE_SECRET` (или `AUTH_BOT_SECRET`), `LOGGER_LEVEL`, `LOGGER_FORMAT`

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

CLI работает как тонкий HTTP-клиент и сохраняет текущую сессию (`JWT`, `UUID` пользователя, логин и `API URL`) локально в `~/.pgc_brief/session.json`.

### Быстрый сценарий

```bash
# 1. Зарегистрироваться (или войти через login) — JWT и URL сохранятся в ~/.pgc_brief/session.json
./bin/cli register danya --api-url http://localhost:8080
# или для существующего пользователя:
./bin/cli login danya

# 2. Загрузить запись с названием и дождаться завершения обработки
./bin/cli load ./meeting.mp3 -t "Планерка команды" --wait

# 3. Посмотреть список встреч (поддерживаются --limit и --offset)
./bin/cli list --limit 20 --offset 0

# 4. Работать со встречей можно по названию, короткому ID (первые символы) или полному UUID
./bin/cli get "Планерка команды"
./bin/cli rename "Планерка команды" "Еженедельный синк"
./bin/cli chat -m "Еженедельный синк" "Какие задачи поставили?"
./bin/cli export "Еженедельный синк" ./summary.txt
```

### Глобальные флаги и ENV

Приоритет определения токена и адреса сервера: **Флаг** → **ENV** → **Сессия (`~/.pgc_brief/session.json`)**.

- `--token <jwt>` (или ENV `PGC_BRIEF_TOKEN`) — передать JWT токен напрямую
- `--api-url <url>` (или ENV `PGC_BRIEF_API_URL`, по умолчанию `http://localhost:8080`) — адрес HTTP API сервера

### Справочник команд CLI

| Команда | Алиасы | Описание |
|---------|--------|----------|
| `register <username> [-p <password>]` | — | Регистрация пользователя с паролем и сохранение JWT сессии |
| `login <username> [-p <password>]` | — | Вход по логину/паролю и сохранение JWT сессии |
| `logout` | — | Удаление локальной сессии (`~/.pgc_brief/session.json`) |
| `whoami` | — | Показать статус авторизации, пользователя и `API URL` |
| `load <path> [-t <title>] [-w]` | — | Загрузка файла; `-t` задаёт название, `-w` (`--wait`) ждёт завершения |
| `list [--limit N] [--offset M]` | `ls` | Список встреч с пагинацией (ID, название, статус, дата) |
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

Бот ориентирован на управление кнопками и работу с названиями встреч без копирования UUID. Для взаимодействия с сервером бот подтверждает свою личность заголовком `X-Bot-Secret` и получает индивидуальный JWT для каждого Telegram-пользователя.

### Начало работы
1. Откройте бота в Telegram и нажмите **Start** (`/start`).
2. Бот автоматически зарегистрирует вас и покажет постоянное нижнее меню:
   - **📋 Мои встречи** — интерактивный список встреч с серверной пагинацией и статусами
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
- **🗑 Удалить** — удалить встречу (с подтверждением, удаляет запись и файл)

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
├── password_hash (TEXT)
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

**Публичные:**
- `POST /api/auth/register` — регистрация CLI-пользователя с паролем и выдача JWT
- `POST /api/auth/login` — вход CLI-пользователя по логину/паролю и выдача JWT
- `POST /api/auth/telegram` — выдача JWT для Telegram-пользователя (требует заголовок `X-Bot-Secret`)
- `GET /api/health` — проверка работоспособности

**Защищённые (требуют заголовок `Authorization: Bearer <JWT>`):**
- `POST /api/meetings/load` — загрузка файла (поддерживает опциональное поле `title`, ограничение `uploads.max_size_mb`)
- `GET /api/meetings?limit=20&offset=0` — список встреч пользователя с пагинацией
- `GET /api/meetings/search?query=...` — поиск встреч
- `GET /api/meetings/{id}` — информация о встрече
- `PATCH /api/meetings/{id}` — переименование встречи (`{title}`)
- `GET /api/meetings/{id}/status` — статус обработки
- `GET /api/meetings/{id}/transcription` — полная информация (встреча + транскрипция + выжимка)
- `GET /api/meetings/{id}/export` — экспорт в `.txt`
- `POST /api/meetings/{id}/retry` — повторная обработка
- `DELETE /api/meetings/{id}` — удаление встречи и связанного файла
- `POST /api/chat` — вопрос к LLM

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

| Провайдер                    | Конфиг | Возможности / параметры | Статус |
|------------------------------|--------|-------------------------|--------|
| `mock`                       | `speech.provider: mock` | Тестовая заглушка (`transcription`, `delay`) | ✅ Рабочий |
| `salutespeech`               | `speech.provider: salutespeech` | Интеграция с SaluteSpeech REST API (`api_key`, `scope`, `base_url`, `ca_cert`) | ✅ Рабочий |
| `local` (Whisper.cpp server) | `speech.provider: local` | Локальное распознавание речи | ✅ Рабочий |

### LLM-клиент

| Провайдер | Конфиг | Возможности / параметры | Статус |
|-----------|--------|-------------------------|--------|
| `mock` | `llm.provider: mock` | Тестовая заглушка (`summary`, `chat_response`) | ✅ Рабочий |
| `ollama` | `llm.provider: ollama` | Локальные модели через Ollama (`base_url`, `model`) | ✅ Рабочий |
| `gigachat` | `llm.provider: gigachat` | Интеграция с GigaChat API (`api_key`, `scope`, `model`, `base_url`, `ca_cert`) | ✅ Рабочий |

Переключение через `configs/config.yaml` или переменные окружения без изменения кода.

## 📁 Структура проекта

```
pgc_brief/
├── cmd/
│   ├── app/            — HTTP сервер + worker pool + миграции
│   ├── cli/            — CLI-утилита (тонкий клиент)
│   └── bot/            — Telegram-бот (тонкий клиент)
├── internal/
│   ├── api/http/       — REST API (chi), JWT middleware
│   ├── app/            — Dependency injection
│   ├── auth/           — Генерация и проверка JWT
│   ├── bot/            — Telegram-бот (telebot.v3)
│   ├── client/http/    — HTTP клиент
│   ├── config/         — Конфигурация (config.go + telegram.go, viper)
│   ├── domain/         — Доменные модели и ошибки
│   ├── handler/        — Command dispatcher
│   ├── llm/            — LLM-клиенты (mock/ollama/gigachat)
│   ├── logger/         — Zap + маскирование секретов
│   ├── repository/
│   │   └── postgres/   — Репозитории (sqlx + PostgreSQL) и SQL-миграции (goose)
│   ├── service/        — Бизнес-логика
│   ├── speech/         — Speech-клиенты (mock/salutespeech/local)
│   └── worker/         — Worker pool и поллер задач
├── configs/            — Конфигурация (config.yaml, telegram.yaml)
├── Dockerfile_app      — Образ сервера
├── Dockerfile_bot      — Образ Telegram-бота
├── docker-compose.yml
└── README.md
```

## 🔒 Безопасность

- Аутентификация по HS256 JWT (`Authorization: Bearer <token>`); `user_id` берётся только из валидированного токена
- CLI-пароли хешируются с помощью `bcrypt`; Telegram-бот авторизуется по сервисному секрету `X-Bot-Secret`
- Все запросы фильтруются по `user_id` — пользователь видит только свои встречи
- Проверка прав доступа на уровне сервиса и репозитория
- Внутренние технические ошибки логируются на сервере и не утекают в HTTP-ответы клиенту
- Непривилегированный пользователь (`appuser`) в Docker-контейнерах
- Интеграционные тесты на разграничение данных
- Секреты маскируются в логах

## ⚡ Асинхронная обработка

- PostgreSQL используется как постоянный источник задач (`FOR UPDATE SKIP LOCKED`) + мгновенное пробуждение поллера через `Notify()`
- Канал задач с буфером (`worker.queue_size`) и пул воркеров (`worker.max_concurrent`) ограничивают параллелизм без потери задач при пиковой нагрузке
- Уникальный partial index в БД гарантирует не более одной активной задачи на встречу
- Двухэтапный graceful shutdown с ожиданием завершения текущих задач в пределах тайм-аута
- Восстановление задач из всех нетерминальных состояний (`created`, `processing`, `transcribed`, `summarized`) после перезапуска
- Статусы: `created` → `processing` → `transcribed` → `summarized` → `completed` / `failed`

## 📝 Направления развития

- Rate limiting для API
- Метрики и tracing (Prometheus, Jaeger)
