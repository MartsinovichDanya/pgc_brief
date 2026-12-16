package domain

import "errors"

// Ошибки бизнес-логики.
var (
	// ErrNotFound — сущность не найдена.
	ErrNotFound = errors.New("entity not found")

	// ErrAccessDenied — доступ запрещён (пользователь не является владельцем).
	ErrAccessDenied = errors.New("access denied")

	// ErrAlreadyExists — сущность уже существует.
	ErrAlreadyExists = errors.New("entity already exists")

	// ErrInvalidCredentials — неверный логин или пароль.
	ErrInvalidCredentials = errors.New("invalid credentials")

	// ErrInvalidStatus — недопустимый статус для выполнения операции.
	ErrInvalidStatus = errors.New("invalid status for this operation")

	// ErrFileNotFound — файл не найден.
	ErrFileNotFound = errors.New("file not found")

	// ErrUnsupportedFormat — формат файла не поддерживается.
	ErrUnsupportedFormat = errors.New("unsupported file format")

	// ErrSpeechClient — ошибка speech-клиента.
	ErrSpeechClient = errors.New("speech client error")

	// ErrLLMClient — ошибка LLM-клиента.
	ErrLLMClient = errors.New("llm client error")

	// ErrDatabase — ошибка базы данных.
	ErrDatabase = errors.New("database error")
)
