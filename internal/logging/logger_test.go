package logging

import "testing"

func TestRedactValue(t *testing.T) {
	fields := RedactLogFields(map[string]any{
		"api_key":       "secret",
		"Authorization": "Bearer token",
		"article_count": 12,
		"content":       "body",
	})

	if fields["api_key"] != "[REDACTED]" {
		t.Fatalf("api_key was not redacted: %v", fields["api_key"])
	}
	if fields["Authorization"] != "[REDACTED]" {
		t.Fatalf("authorization was not redacted: %v", fields["Authorization"])
	}
	if fields["content"] != "[REDACTED]" {
		t.Fatalf("content was not redacted: %v", fields["content"])
	}
	if fields["article_count"] != 12 {
		t.Fatalf("non-sensitive field changed: %v", fields["article_count"])
	}
}

func TestRequestIDContext(t *testing.T) {
	ctx := WithRequestID(t.Context(), "req-test")
	if got := RequestIDFromContext(ctx); got != "req-test" {
		t.Fatalf("expected request id from context, got %q", got)
	}
}

