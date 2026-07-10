package miniflux

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"MrRSS/internal/handlers/core"
	"MrRSS/internal/handlers/response"
	"MrRSS/internal/logging"
	"MrRSS/internal/miniflux"
)

// syncMutex serializes Miniflux feed list syncs to prevent concurrent sync operations.
// Without this, multiple refreshFeeds() calls could spawn overlapping goroutines,
// each creating independent FeedSyncService instances.
var syncMutex sync.Mutex

func getMinifluxClient(h *core.Handler) (*miniflux.Client, error) {
	serverURL, _ := h.DB.GetSetting("miniflux_server_url")
	apiKey, err := h.DB.GetEncryptedSetting("miniflux_api_key")
	if err != nil {
		return nil, err
	}
	return miniflux.NewClient(serverURL, apiKey), nil
}

func checkMinifluxEnabled(h *core.Handler) bool {
	enabled, _ := h.DB.GetSetting("miniflux_enabled")
	return enabled == "true"
}

func isDiagnosticLoggingEnabled(h *core.Handler) bool {
	enabled, _ := h.DB.GetSetting("miniflux_diagnostic_logging")
	return enabled == "true"
}

func minifluxHandlerLogger(r *http.Request) *slogLogger {
	return &slogLogger{ctx: r.Context()}
}

type slogLogger struct {
	ctx context.Context
}

func (l *slogLogger) Info(msg string, args ...any) {
	logging.WithRequest(l.ctx, logging.Component("miniflux")).InfoContext(l.ctx, msg, args...)
}

func (l *slogLogger) Debug(msg string, args ...any) {
	logging.WithRequest(l.ctx, logging.Component("miniflux")).DebugContext(l.ctx, msg, args...)
}

func (l *slogLogger) Error(msg string, args ...any) {
	logging.WithRequest(l.ctx, logging.Component("miniflux")).ErrorContext(l.ctx, msg, args...)
}

func countEntriesByStatus(entries []miniflux.Entry) (read, unread, removed int) {
	for _, entry := range entries {
		switch entry.Status {
		case "read":
			read++
		case "unread":
			unread++
		case "removed":
			removed++
		}
	}
	return read, unread, removed
}

func counterKeys(counters map[string]int) []string {
	keys := make([]string, 0, len(counters))
	for key := range counters {
		keys = append(keys, key)
	}
	return keys
}

// HandleFeeds proxies Miniflux feeds list
func HandleFeeds(h *core.Handler, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		response.Error(w, nil, http.StatusMethodNotAllowed)
		return
	}
	if !checkMinifluxEnabled(h) {
		response.Error(w, nil, http.StatusBadRequest)
		return
	}
	client, err := getMinifluxClient(h)
	if err != nil {
		response.Error(w, err, http.StatusInternalServerError)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	feeds, err := client.GetFeeds(ctx)
	if err != nil {
		miniflux.Logger.Printf("[Miniflux Handler] HandleFeeds failed: %v", err)
		response.Error(w, err, http.StatusInternalServerError)
		return
	}
	miniflux.Logger.Printf("[Miniflux Handler] HandleFeeds: %d feeds", len(feeds))
	response.JSON(w, feeds)
}

// HandleCategories proxies Miniflux categories list
func HandleCategories(h *core.Handler, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		response.Error(w, nil, http.StatusMethodNotAllowed)
		return
	}
	if !checkMinifluxEnabled(h) {
		response.Error(w, nil, http.StatusBadRequest)
		return
	}
	client, err := getMinifluxClient(h)
	if err != nil {
		response.Error(w, err, http.StatusInternalServerError)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	categories, err := client.GetCategoriesWithCounts(ctx)
	if err != nil {
		miniflux.Logger.Printf("[Miniflux Handler] HandleCategories failed: %v", err)
		response.Error(w, err, http.StatusInternalServerError)
		return
	}
	miniflux.Logger.Printf("[Miniflux Handler] HandleCategories: %d categories", len(categories))
	response.JSON(w, categories)
}

// HandleCounters proxies Miniflux unread/read counters
func HandleCounters(h *core.Handler, w http.ResponseWriter, r *http.Request) {
	logger := minifluxHandlerLogger(r)
	start := time.Now()
	if r.Method != http.MethodGet {
		response.Error(w, nil, http.StatusMethodNotAllowed)
		return
	}
	if !checkMinifluxEnabled(h) {
		response.Error(w, nil, http.StatusBadRequest)
		return
	}
	client, err := getMinifluxClient(h)
	if err != nil {
		response.Error(w, err, http.StatusInternalServerError)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	counters, err := client.GetCounters(ctx)
	if err != nil {
		logger.Error("counters failed",
			"operation", "counters",
			"duration_ms", time.Since(start).Milliseconds(),
			"error", err,
		)
		response.Error(w, err, http.StatusInternalServerError)
		return
	}
	logger.Info("counters completed",
		"operation", "counters",
		"unread_feed_count", len(counters.Unreads),
		"read_feed_count", len(counters.Reads),
		"duration_ms", time.Since(start).Milliseconds(),
	)
	if isDiagnosticLoggingEnabled(h) {
		logger.Debug("counters diagnostic",
			"operation", "counters",
			"unread_feed_ids", counterKeys(counters.Unreads),
			"read_feed_ids", counterKeys(counters.Reads),
		)
	}
	response.JSON(w, counters)
}

// HandleArticles proxies Miniflux articles list
func HandleArticles(h *core.Handler, w http.ResponseWriter, r *http.Request) {
	logger := minifluxHandlerLogger(r)
	start := time.Now()
	if r.Method != http.MethodGet {
		response.Error(w, nil, http.StatusMethodNotAllowed)
		return
	}
	if !checkMinifluxEnabled(h) {
		response.Error(w, nil, http.StatusBadRequest)
		return
	}
	client, err := getMinifluxClient(h)
	if err != nil {
		response.Error(w, err, http.StatusInternalServerError)
		return
	}

	filter := miniflux.EntryFilter{
		Direction: "desc",
		Order:     "published_at",
		Limit:     50,
	}

	if v := r.URL.Query().Get("feed_id"); v != "" {
		filter.FeedID, _ = strconv.ParseInt(v, 10, 64)
	}
	if v := r.URL.Query().Get("category_id"); v != "" {
		filter.CategoryID, _ = strconv.ParseInt(v, 10, 64)
	}
	if v := r.URL.Query().Get("status"); v != "" {
		filter.Status = v
	}
	if v := r.URL.Query().Get("starred"); v == "true" {
		starred := true
		filter.Starred = &starred
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			filter.Limit = n
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			filter.Offset = n
		}
	}
	if v := r.URL.Query().Get("search"); v != "" {
		filter.Search = v
	}

	// When no status filter is specified, explicitly request only "read" and "unread"
	// entries to exclude "removed" entries from the Miniflux API response.
	// Miniflux API supports repeating the "status" parameter to filter by multiple statuses (v2.0.24+).
	if filter.Status == "" && len(filter.Statuses) == 0 {
		filter.Statuses = []string{"read", "unread"}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	var result *miniflux.EntriesResponse
	var endpoint string
	if filter.FeedID > 0 {
		endpoint = fmt.Sprintf("feed_id=%d", filter.FeedID)
		result, err = client.GetFeedEntries(ctx, filter.FeedID, filter)
	} else if filter.CategoryID > 0 {
		endpoint = fmt.Sprintf("category_id=%d", filter.CategoryID)
		result, err = client.GetCategoryEntries(ctx, filter.CategoryID, filter)
	} else {
		endpoint = "all"
		result, err = client.GetEntries(ctx, filter)
	}
	if err != nil {
		logger.Error("articles failed",
			"operation", "articles",
			"endpoint", endpoint,
			"remote_feed_id", filter.FeedID,
			"category_id", filter.CategoryID,
			"status_filter", filter.Status,
			"starred_filter", filter.Starred != nil && *filter.Starred,
			"limit", filter.Limit,
			"offset", filter.Offset,
			"duration_ms", time.Since(start).Milliseconds(),
			"error", err,
		)
		response.Error(w, err, http.StatusInternalServerError)
		return
	}
	readCount, unreadCount, removedCount := countEntriesByStatus(result.Entries)
	logger.Info("articles completed",
		"operation", "articles",
		"endpoint", endpoint,
		"remote_feed_id", filter.FeedID,
		"category_id", filter.CategoryID,
		"status_filter", filter.Status,
		"starred_filter", filter.Starred != nil && *filter.Starred,
		"limit", filter.Limit,
		"offset", filter.Offset,
		"entry_count", len(result.Entries),
		"total", result.Total,
		"read_count", readCount,
		"unread_count", unreadCount,
		"removed_count", removedCount,
		"duration_ms", time.Since(start).Milliseconds(),
	)
	response.JSON(w, result)
}

// HandleArticle proxies a single Miniflux article
func HandleArticle(h *core.Handler, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		response.Error(w, nil, http.StatusMethodNotAllowed)
		return
	}
	if !checkMinifluxEnabled(h) {
		response.Error(w, nil, http.StatusBadRequest)
		return
	}
	client, err := getMinifluxClient(h)
	if err != nil {
		response.Error(w, err, http.StatusInternalServerError)
		return
	}

	idStr := r.URL.Query().Get("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		response.Error(w, err, http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	entry, err := client.GetEntry(ctx, id)
	if err != nil {
		miniflux.Logger.Printf("[Miniflux Handler] HandleArticle failed (id=%d): %v", id, err)
		response.Error(w, err, http.StatusInternalServerError)
		return
	}
	miniflux.Logger.Printf("[Miniflux Handler] HandleArticle (id=%d): %q", id, entry.Title)
	response.JSON(w, entry)
}

// HandleUpdateStatus updates article status (read/unread/star)
func HandleUpdateStatus(h *core.Handler, w http.ResponseWriter, r *http.Request) {
	logger := minifluxHandlerLogger(r)
	start := time.Now()
	if r.Method != http.MethodPost {
		response.Error(w, nil, http.StatusMethodNotAllowed)
		return
	}
	if !checkMinifluxEnabled(h) {
		response.Error(w, nil, http.StatusBadRequest)
		return
	}
	client, err := getMinifluxClient(h)
	if err != nil {
		response.Error(w, err, http.StatusInternalServerError)
		return
	}

	var req struct {
		EntryIDs []int64 `json:"entry_ids"`
		Status   string  `json:"status"`
		Starred  *bool   `json:"starred"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, err, http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	// Route to ToggleBookmark when only star is being toggled (no status change).
	// This uses the dedicated bookmark endpoint (PUT /v1/entries/{id}/bookmark)
	// which is available on all Miniflux versions, unlike the "starred" parameter
	// on PUT /v1/entries which requires Miniflux v2.3.2+.
	if req.Status == "" && req.Starred != nil {
		for _, entryID := range req.EntryIDs {
			if err := client.ToggleBookmark(ctx, entryID); err != nil {
				logger.Error("bookmark toggle failed",
					"operation", "toggle_bookmark",
					"entry_id", entryID,
					"duration_ms", time.Since(start).Milliseconds(),
					"error", err,
				)
				response.Error(w, err, http.StatusInternalServerError)
				return
			}
		}
		logger.Info("bookmark toggle completed",
			"operation", "toggle_bookmark",
			"entry_count", len(req.EntryIDs),
			"entry_ids", req.EntryIDs,
			"duration_ms", time.Since(start).Milliseconds(),
		)
		response.JSON(w, map[string]bool{"success": true})
		return
	}

	if err := client.UpdateEntries(ctx, req.EntryIDs, req.Status, req.Starred); err != nil {
		logger.Error("status update failed",
			"operation", "update_status",
			"entry_count", len(req.EntryIDs),
			"entry_ids", req.EntryIDs,
			"status", req.Status,
			"starred", req.Starred,
			"duration_ms", time.Since(start).Milliseconds(),
			"error", err,
		)
		response.Error(w, err, http.StatusInternalServerError)
		return
	}
	logger.Info("status update completed",
		"operation", "update_status",
		"entry_count", len(req.EntryIDs),
		"entry_ids", req.EntryIDs,
		"status", req.Status,
		"starred", req.Starred,
		"duration_ms", time.Since(start).Milliseconds(),
	)
	response.JSON(w, map[string]bool{"success": true})
}

// HandleMarkFeedRead marks all entries in a feed as read
func HandleMarkFeedRead(h *core.Handler, w http.ResponseWriter, r *http.Request) {
	logger := minifluxHandlerLogger(r)
	start := time.Now()
	if r.Method != http.MethodPost {
		response.Error(w, nil, http.StatusMethodNotAllowed)
		return
	}
	if !checkMinifluxEnabled(h) {
		response.Error(w, nil, http.StatusBadRequest)
		return
	}
	client, err := getMinifluxClient(h)
	if err != nil {
		response.Error(w, err, http.StatusInternalServerError)
		return
	}

	idStr := r.URL.Query().Get("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		response.Error(w, err, http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := client.MarkFeedAsRead(ctx, id); err != nil {
		logger.Error("mark feed read failed",
			"operation", "mark_feed_read",
			"remote_feed_id", id,
			"duration_ms", time.Since(start).Milliseconds(),
			"error", err,
		)
		response.Error(w, err, http.StatusInternalServerError)
		return
	}
	logger.Info("mark feed read completed",
		"operation", "mark_feed_read",
		"remote_feed_id", id,
		"duration_ms", time.Since(start).Milliseconds(),
	)
	response.JSON(w, map[string]bool{"success": true})
}

// HandleMarkCategoryRead marks all entries in a category as read
func HandleMarkCategoryRead(h *core.Handler, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.Error(w, nil, http.StatusMethodNotAllowed)
		return
	}
	if !checkMinifluxEnabled(h) {
		response.Error(w, nil, http.StatusBadRequest)
		return
	}
	client, err := getMinifluxClient(h)
	if err != nil {
		response.Error(w, err, http.StatusInternalServerError)
		return
	}

	idStr := r.URL.Query().Get("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		response.Error(w, err, http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := client.MarkCategoryAsRead(ctx, id); err != nil {
		miniflux.Logger.Printf("[Miniflux Handler] HandleMarkCategoryRead failed (id=%d): %v", id, err)
		response.Error(w, err, http.StatusInternalServerError)
		return
	}
	miniflux.Logger.Printf("[Miniflux Handler] HandleMarkCategoryRead (id=%d)", id)
	response.JSON(w, map[string]bool{"success": true})
}

// HandleMarkAllRead marks all entries as read
func HandleMarkAllRead(h *core.Handler, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.Error(w, nil, http.StatusMethodNotAllowed)
		return
	}
	if !checkMinifluxEnabled(h) {
		response.Error(w, nil, http.StatusBadRequest)
		return
	}
	client, err := getMinifluxClient(h)
	if err != nil {
		response.Error(w, err, http.StatusInternalServerError)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := client.MarkAllAsRead(ctx); err != nil {
		miniflux.Logger.Printf("[Miniflux Handler] HandleMarkAllRead failed: %v", err)
		response.Error(w, err, http.StatusInternalServerError)
		return
	}
	miniflux.Logger.Printf("[Miniflux Handler] HandleMarkAllRead: success")
	response.JSON(w, map[string]bool{"success": true})
}

// HandleTestConnection tests the Miniflux connection
func HandleTestConnection(h *core.Handler, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.Error(w, nil, http.StatusMethodNotAllowed)
		return
	}

	serverURL, _ := h.DB.GetSetting("miniflux_server_url")
	apiKey, _ := h.DB.GetEncryptedSetting("miniflux_api_key")
	if serverURL == "" {
		response.JSON(w, map[string]interface{}{
			"success": false,
			"error":   "Miniflux server URL is not configured",
		})
		return
	}
	if apiKey == "" {
		response.JSON(w, map[string]interface{}{
			"success": false,
			"error":   "Miniflux API key is not configured",
		})
		return
	}

	client := miniflux.NewClient(serverURL, apiKey)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := client.TestConnection(ctx); err != nil {
		miniflux.Logger.Printf("[Miniflux Handler] Connection test failed: %v", err)
		response.JSON(w, map[string]interface{}{
			"success": false,
			"error":   err.Error(),
		})
		return
	}

	miniflux.Logger.Printf("[Miniflux Handler] Connection test successful (server=%s)", serverURL)

	response.JSON(w, map[string]interface{}{
		"success": true,
		"message": "Connection to Miniflux server successful",
	})
}

// HandleSync performs a feed list sync with the Miniflux server.
func HandleSync(h *core.Handler, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.Error(w, nil, http.StatusMethodNotAllowed)
		return
	}
	if !checkMinifluxEnabled(h) {
		response.Error(w, nil, http.StatusBadRequest)
		return
	}

	serverURL, _ := h.DB.GetSetting("miniflux_server_url")
	apiKey, _ := h.DB.GetEncryptedSetting("miniflux_api_key")
	if serverURL == "" || apiKey == "" {
		response.Error(w, nil, http.StatusBadRequest)
		return
	}

	go func() {
		syncMutex.Lock()
		defer syncMutex.Unlock()

		syncService := miniflux.NewFeedSyncService(serverURL, apiKey, h.DB)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		miniflux.Logger.Printf("[Miniflux Sync] Starting feed list sync...")
		result := syncService.Sync(ctx)

		lastSyncTime := time.Now().Format(time.RFC3339)
		_ = h.DB.SetSetting("miniflux_last_sync_time", lastSyncTime)

		if result.SessionErr != nil {
			miniflux.Logger.Printf("[Miniflux Sync] Failed: %v", result.SessionErr)
		} else {
			miniflux.Logger.Printf("[Miniflux Sync] Completed: %d feeds synced, duration=%s",
				result.FeedsSynced, result.Duration)
		}
	}()

	response.JSON(w, map[string]interface{}{
		"status":  "sync_started",
		"message": "Miniflux feed list sync started",
	})
}

// HandleSyncStatus returns the current Miniflux feed list sync status.
func HandleSyncStatus(h *core.Handler, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		response.Error(w, nil, http.StatusMethodNotAllowed)
		return
	}

	lastSyncStr, _ := h.DB.GetSetting("miniflux_last_sync_time")
	var lastSyncTime *time.Time
	if lastSyncStr != "" {
		if ts, err := time.Parse(time.RFC3339, lastSyncStr); err == nil {
			lastSyncTime = &ts
		}
	}

	response.JSON(w, map[string]interface{}{
		"last_sync_time": lastSyncTime,
	})
}
