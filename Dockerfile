# ============ Build stage ============
FROM golang:1.26-alpine AS builder

# Устанавливаем ca-certificates для HTTPS-запросов
RUN apk --no-cache add ca-certificates tzdata

WORKDIR /app

# Копируем зависимости
COPY go.mod go.sum ./
RUN go mod download

# Копируем исходный код
COPY . .

# Сборка сервера
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /app/bin/app ./cmd/app

# Сборка бота
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /app/bin/bot ./cmd/bot

# ============ Runtime stage ============
FROM alpine:3.19

RUN apk --no-cache add ca-certificates tzdata

# Создаём пользователя (не root)
RUN addgroup -S appgroup && adduser -S appuser -G appgroup

WORKDIR /app

# Копируем бинарники из builder
COPY --from=builder /app/bin/app ./bin/app
COPY --from=builder /app/bin/bot ./bin/bot

# Копируем конфигурацию и миграции
COPY --from=builder /app/configs/ ./configs/
COPY --from=builder /app/migrations/ ./migrations/

# Создаём директорию для загрузок
RUN mkdir -p uploads && chown -R appuser:appgroup /app

# Переключаемся на непривилегированного пользователя
USER appuser

# Открываем порт
EXPOSE 8080

# Health check
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD wget --no-verbose --tries=1 --spider http://localhost:8080/api/health || exit 1

# По умолчанию запускаем сервер
CMD ["./bin/app"]
