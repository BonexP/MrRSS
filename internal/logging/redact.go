package logging

import (
	"fmt"
	"strings"
)

var sensitiveKeyFragments = []string{
	"api_key",
	"apikey",
	"authorization",
	"auth_token",
	"content",
	"cookie",
	"password",
	"secret",
	"token",
}

func RedactValue(key string, value any) any {
	if IsSensitiveKey(key) {
		return "[REDACTED]"
	}
	if value == nil {
		return nil
	}
	switch v := value.(type) {
	case string:
		if len(v) > 500 {
			return v[:500] + "...[truncated]"
		}
		return v
	case error:
		return v.Error()
	default:
		return value
	}
}

func IsSensitiveKey(key string) bool {
	lower := strings.ToLower(key)
	for _, fragment := range sensitiveKeyFragments {
		if strings.Contains(lower, fragment) {
			return true
		}
	}
	return false
}

func RedactMap(fields map[string]any) map[string]any {
	redacted := make(map[string]any, len(fields))
	for key, value := range fields {
		redacted[key] = RedactValue(key, value)
	}
	return redacted
}

func RedactLogFields(fields map[string]any) map[string]any {
	if fields == nil {
		return nil
	}
	return RedactMap(fields)
}

func FormatError(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprint(err)
}

