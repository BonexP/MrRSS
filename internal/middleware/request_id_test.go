package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"MrRSS/internal/logging"
)

func TestRequestIDGeneratesAndPropagates(t *testing.T) {
	var contextRequestID string
	handler := RequestID()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contextRequestID = logging.RequestIDFromContext(r.Context())
	}))

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/test", nil))

	headerRequestID := rr.Header().Get(logging.RequestIDHeader)
	if headerRequestID == "" {
		t.Fatal("expected response request id header")
	}
	if contextRequestID != headerRequestID {
		t.Fatalf("context/header request id mismatch: %q != %q", contextRequestID, headerRequestID)
	}
}

func TestRequestIDPreservesIncomingHeader(t *testing.T) {
	handler := RequestID()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := logging.RequestIDFromContext(r.Context()); got != "client-123" {
			t.Fatalf("expected incoming request id, got %q", got)
		}
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/test", nil)
	req.Header.Set(logging.RequestIDHeader, "client-123")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if got := rr.Header().Get(logging.RequestIDHeader); got != "client-123" {
		t.Fatalf("expected response request id header, got %q", got)
	}
}

