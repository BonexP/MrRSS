package logs

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"MrRSS/internal/handlers/core"
	"MrRSS/internal/handlers/response"
	"MrRSS/internal/logging"
)

type frontendLogRequest struct {
	Level     string         `json:"level"`
	Namespace string         `json:"namespace"`
	Message   string         `json:"message"`
	RequestID string         `json:"request_id"`
	Fields    map[string]any `json:"fields"`
	Time      string         `json:"time"`
}

func HandleFrontendLog(_ *core.Handler, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.Error(w, nil, http.StatusMethodNotAllowed)
		return
	}

	var req frontendLogRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		response.Error(w, err, http.StatusBadRequest)
		return
	}

	if req.RequestID != "" {
		r = r.WithContext(logging.WithRequestID(r.Context(), logging.SanitizeRequestID(req.RequestID)))
	}

	fields := logging.RedactLogFields(req.Fields)
	args := []any{
		"component", "frontend",
		"namespace", req.Namespace,
	}
	for key, value := range fields {
		args = append(args, key, value)
	}
	if req.Time != "" {
		if ts, err := time.Parse(time.RFC3339Nano, req.Time); err == nil {
			args = append(args, "frontend_time", ts.Format(time.RFC3339Nano))
		}
	}

	logger := logging.WithRequest(r.Context(), logging.Component("frontend"))
	switch strings.ToLower(req.Level) {
	case "debug":
		logger.DebugContext(r.Context(), req.Message, args...)
	case "warn", "warning":
		logger.WarnContext(r.Context(), req.Message, args...)
	case "error":
		logger.ErrorContext(r.Context(), req.Message, args...)
	default:
		logger.InfoContext(r.Context(), req.Message, args...)
	}

	response.JSON(w, map[string]bool{"success": true})
}
