package middleware

import (
	"log"
	"log/slog"
	"net/http"
	"time"

	"MrRSS/internal/logging"
)

// responseWriter wraps http.ResponseWriter to capture the status code.
type responseWriter struct {
	http.ResponseWriter
	statusCode int
	written    bool
}

func newResponseWriter(w http.ResponseWriter) *responseWriter {
	return &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
}

func (rw *responseWriter) WriteHeader(code int) {
	if !rw.written {
		rw.statusCode = code
		rw.written = true
	}
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseWriter) Write(b []byte) (int, error) {
	if !rw.written {
		rw.written = true
	}
	return rw.ResponseWriter.Write(b)
}

// Logger returns a middleware that logs HTTP requests.
func Logger() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rw := newResponseWriter(w)

			next.ServeHTTP(rw, r)

			duration := time.Since(start)
			logging.WithRequest(r.Context(), logging.Component("http")).InfoContext(r.Context(), "request completed",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rw.statusCode,
				"duration_ms", duration.Milliseconds(),
				"remote_addr", r.RemoteAddr,
			)
		})
	}
}

// LoggerWithConfig returns a logger middleware with custom configuration.
type LoggerConfig struct {
	// SkipPaths is a list of paths to skip logging for.
	SkipPaths []string
	// LogFunc is a custom log function. Defaults to log.Printf.
	LogFunc func(format string, v ...interface{})
	// StructuredLogFunc is used when callers want structured request fields.
	StructuredLogFunc func(r *http.Request, status int, duration time.Duration)
}

func LoggerWithConfig(config LoggerConfig) Middleware {
	if config.LogFunc == nil {
		config.LogFunc = log.Printf
	}

	skipMap := make(map[string]bool)
	for _, path := range config.SkipPaths {
		skipMap[path] = true
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip logging for certain paths
			if skipMap[r.URL.Path] {
				next.ServeHTTP(w, r)
				return
			}

			start := time.Now()
			rw := newResponseWriter(w)

			next.ServeHTTP(rw, r)

			duration := time.Since(start)
			if config.StructuredLogFunc != nil {
				config.StructuredLogFunc(r, rw.statusCode, duration)
			} else {
				config.LogFunc("[%s] %s %s %d %v",
					r.Method,
					r.URL.Path,
					r.RemoteAddr,
					rw.statusCode,
					duration,
				)
			}
		})
	}
}

// RequestID attaches a request ID to every request and echoes it to the response.
func RequestID() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestID := logging.SanitizeRequestID(r.Header.Get(logging.RequestIDHeader))
			if requestID == "" {
				requestID = logging.NewRequestID()
			}
			w.Header().Set(logging.RequestIDHeader, requestID)
			next.ServeHTTP(w, r.WithContext(logging.WithRequestID(r.Context(), requestID)))
		})
	}
}

func DefaultStructuredRequestLog(r *http.Request, status int, duration time.Duration) {
	attrs := []any{
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path),
		slog.Int("status", status),
		slog.Int64("duration_ms", duration.Milliseconds()),
		slog.String("remote_addr", r.RemoteAddr),
	}
	logging.WithRequest(r.Context(), logging.Component("http")).Info("request completed", attrs...)
}
