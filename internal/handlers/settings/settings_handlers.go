package settings

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"MrRSS/internal/handlers/core"
	"MrRSS/internal/handlers/response"
	"MrRSS/internal/logging"
)

// safeGetEncryptedSetting safely retrieves an encrypted setting, returning empty string on error.
// This prevents JSON encoding errors when encrypted data is corrupted or cannot be decrypted.
func safeGetEncryptedSetting(h *core.Handler, key string) string {
	value, err := h.DB.GetEncryptedSetting(key)
	if err != nil {
		log.Printf("Warning: Failed to decrypt setting %s: %v. Returning empty string.", key, err)
		return ""
	}
	return sanitizeValue(value)
}

// safeGetSetting safely retrieves a setting, returning empty string on error.
func safeGetSetting(h *core.Handler, key string) string {
	value, err := h.DB.GetSetting(key)
	if err != nil {
		log.Printf("Warning: Failed to retrieve setting %s: %v. Returning empty string.", key, err)
		return ""
	}
	return sanitizeValue(value)
}

// sanitizeValue removes control characters that could break JSON encoding.
func sanitizeValue(value string) string {
	// Remove control characters that could break JSON
	return strings.Map(func(r rune) rune {
		if r < 32 && r != '\t' && r != '\n' && r != '\r' {
			return -1 // Remove control characters except tab, newline, carriage return
		}
		return r
	}, value)
}

// HandleSettings handles GET and POST requests for application settings.
// Uses the definition-driven approach from settings_base.go for cleaner code.
func HandleSettings(h *core.Handler, w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		// Get all settings using the definition-driven approach
		settings := GetAllSettings(h)
		response.JSON(w, settings)

	case http.MethodPost:
		// Parse request body as a generic map
		var req map[string]string
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			response.Error(w, err, http.StatusBadRequest)
			return
		}

		// Detect Miniflux disable: check if miniflux_enabled is changing from "true" to "false"
		var cleanupMiniflux bool
		if val, exists := req["miniflux_enabled"]; exists && val == "false" {
			current, _ := h.DB.GetSetting("miniflux_enabled")
			cleanupMiniflux = current == "true"
		}

		// Detect FreshRSS disable (same pattern)
		var cleanupFreshrss bool
		if val, exists := req["freshrss_enabled"]; exists && val == "false" {
			current, _ := h.DB.GetSetting("freshrss_enabled")
			cleanupFreshrss = current == "true"
		}

		// Save settings using the definition-driven approach
		if err := SaveSettings(h, req); err != nil {
			log.Printf("Failed to save settings: %v", err)
			response.Error(w, err, http.StatusInternalServerError)
			return
		}
		if level, ok := req["log_level"]; ok {
			logging.SetLevel(level)
		}

		// Cleanup Miniflux data after successful disable
		if cleanupMiniflux {
			if err := h.DB.CleanupMinifluxData(); err != nil {
				log.Printf("Failed to cleanup Miniflux data: %v", err)
			}
		}

		// Cleanup FreshRSS data after successful disable
		if cleanupFreshrss {
			if err := h.DB.CleanupFreshRSSData(); err != nil {
				log.Printf("Failed to cleanup FreshRSS data: %v", err)
			}
		}

		// Re-fetch all settings after save to return updated values
		settings := GetAllSettings(h)
		response.JSON(w, settings)

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}
