package miniflux

import (
	"context"
	"fmt"

	"MrRSS/internal/logging"
)

// Logger keeps older Miniflux call sites working while routing them to the
// unified application logger.
var Logger compatLogger

type compatLogger struct{}

func (compatLogger) Printf(format string, v ...interface{}) {
	logging.Component("miniflux").Info(fmt.Sprintf(format, v...))
}

func logInfo(ctx context.Context, message string, args ...any) {
	logging.WithRequest(ctx, logging.Component("miniflux")).InfoContext(ctx, message, args...)
}

func logDebug(ctx context.Context, message string, args ...any) {
	logging.WithRequest(ctx, logging.Component("miniflux")).DebugContext(ctx, message, args...)
}

func logError(ctx context.Context, message string, args ...any) {
	logging.WithRequest(ctx, logging.Component("miniflux")).ErrorContext(ctx, message, args...)
}
