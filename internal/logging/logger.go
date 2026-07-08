package logging

import (
	"context"
	"io"
	"log"
	"log/slog"
	"os"
	"strings"
	"sync"
)

var (
	levelVar = new(slog.LevelVar)
	logger   = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: levelVar}))
	mu       sync.RWMutex
	logFile  *os.File
)

func init() {
	levelVar.Set(slog.LevelInfo)
	slog.SetDefault(logger)
	log.SetOutput(slog.NewLogLogger(logger.Handler(), slog.LevelInfo).Writer())
}

// Init configures the process-wide logger.
func Init(logPath, level string, alsoStdout bool) error {
	mu.Lock()
	defer mu.Unlock()

	levelVar.Set(ParseLevel(level))

	var writer io.Writer = os.Stderr
	if alsoStdout {
		writer = os.Stdout
	}

	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		configureLocked(writer)
		return err
	}

	if logFile != nil {
		_ = logFile.Close()
	}
	logFile = f

	if alsoStdout {
		writer = io.MultiWriter(os.Stdout, f)
	} else {
		writer = f
	}
	configureLocked(writer)
	return nil
}

func configureLocked(writer io.Writer) {
	logger = slog.New(slog.NewTextHandler(writer, &slog.HandlerOptions{Level: levelVar}))
	slog.SetDefault(logger)
	log.SetFlags(0)
	log.SetOutput(slog.NewLogLogger(logger.Handler(), slog.LevelInfo).Writer())
}

// SetLevel updates the runtime logging threshold.
func SetLevel(level string) {
	levelVar.Set(ParseLevel(level))
}

func ParseLevel(level string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func Logger() *slog.Logger {
	mu.RLock()
	defer mu.RUnlock()
	return logger
}

func Component(name string) *slog.Logger {
	return Logger().With("component", name)
}

func WithRequest(ctx context.Context, l *slog.Logger) *slog.Logger {
	if requestID := RequestIDFromContext(ctx); requestID != "" {
		return l.With("request_id", requestID)
	}
	return l
}

func Args(fields map[string]any) []any {
	args := make([]any, 0, len(fields)*2)
	for key, value := range fields {
		args = append(args, key, RedactValue(key, value))
	}
	return args
}

