.PHONY: help build run test test-race lint lint-fix clean migrate-up migrate-down docker-up docker-down

# Помощь
help: ## Показать эту помощь
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

# Сборка приложения
build: ## Сборка приложения
	go build -o bin/app ./cmd/app
	go build -o bin/cli ./cmd/cli

# Запуск приложения
run: ## Запуск сервера
	go run ./cmd/app

# Запуск CLI
cli: ## Запуск CLI
	go run ./cmd/cli

# Тесты
test: ## Запуск всех тестов
	go test -v ./...

test-race: ## Запуск тестов с проверкой race conditions
	go test -race -v ./...

test-cover: ## Запуск тестов с покрытием
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html

# Линтер
lint: ## Запуск линтера
	golangci-lint run ./...

lint-fix: ## Запуск линтера с автоисправлением
	golangci-lint run --fix ./...

# Миграции
migrate-up: ## Применение миграций
	goose -dir migrations postgres "host=localhost port=5432 dbname=pgc_brief user=postgres password=postgres sslmode=disable" up

migrate-down: ## Откат последней миграции
	goose -dir migrations postgres "host=localhost port=5432 dbname=pgc_brief user=postgres password=postgres sslmode=disable" down

migrate-status: ## Статус миграций
	goose -dir migrations postgres "host=localhost port=5432 dbname=pgc_brief user=postgres password=postgres sslmode=disable" status

# Docker
docker-up: ## Запуск docker-compose
	docker-compose up -d

docker-down: ## Остановка docker-compose
	docker-compose down

docker-build: ## Сборка Docker образов
	docker-compose build

# Очистка
clean: ## Очистка артефактов сборки
	rm -rf bin/
	rm -f coverage.out coverage.html

# Форматирование
fmt: ## Форматирование кода
	go fmt ./...
	goimports -w .

# Модули
deps: ## Загрузка зависимостей
	go mod download
	go mod tidy

# Проверка
check: lint test-race ## Запуск линтера и тестов с race detection
