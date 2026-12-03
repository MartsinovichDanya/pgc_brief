# Build stage
FROM golang:1.26-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -o /app/bin/app ./cmd/app
RUN go build -o /app/bin/cli ./cmd/cli

# Runtime stage
FROM alpine:latest
RUN apk --no-cache add ca-certificates
COPY --from=builder /app/bin/ /usr/local/bin/
COPY configs/ /app/configs/
COPY migrations/ /app/migrations/
CMD ["app"]
