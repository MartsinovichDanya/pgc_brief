package logger

import (
	"regexp"
	"strings"
)

// sensitivePatterns — паттерны для поиска чувствительных данных
var sensitivePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(api[_-]?key|apikey|token|secret|password|passwd|pwd)\s*[:=]\s*["']?([^"'\s,}]+)`),
	regexp.MustCompile(`(?i)(authorization|bearer)\s*[:=]\s*["']?([^"'\s,}]+)`),
}

// MaskSecrets маскирует чувствительные данные в строке
func MaskSecrets(value string) string {
	result := value

	for _, pattern := range sensitivePatterns {
		result = pattern.ReplaceAllStringFunc(result, func(match string) string {
			parts := pattern.FindStringSubmatch(match)
			if len(parts) >= 3 {
				secretValue := parts[2]

				// Маскируем значение, оставляя первые 4 символа
				if len(secretValue) > 4 {
					masked := secretValue[:4] + strings.Repeat("*", len(secretValue)-4)
					return strings.Replace(match, secretValue, masked, 1)
				}
				// Если значение короткое, маскируем полностью
				return strings.Replace(match, secretValue, "****", 1)
			}
			return match
		})
	}

	return result
}

// MaskConfigField маскирует значение поля конфигурации
func MaskConfigField(value string) string {
	if value == "" {
		return ""
	}
	if len(value) <= 4 {
		return "****"
	}
	return value[:4] + strings.Repeat("*", len(value)-4)
}
