package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Reader providers never share credentials or data ownership.
func ValidReaderProvider(provider string) bool {
	return provider == "freshrss" || provider == "miniflux"
}

// ReaderConfig contains the provider-specific connection settings.
type ReaderConfig struct {
	Provider  string
	ServerURL string
	Username  string
	Password  string
	APIKey    string
}

// Complete reports whether all credentials required by the provider are present.
func (c ReaderConfig) Complete() bool {
	if !ValidReaderProvider(c.Provider) || strings.TrimSpace(c.ServerURL) == "" {
		return false
	}
	if c.Provider == "miniflux" {
		return strings.TrimSpace(c.APIKey) != ""
	}
	return strings.TrimSpace(c.Username) != "" && c.Password != ""
}

// UpdateReaderFeedStreamIDs updates the server IDs without changing local feed IDs.
func (db *DB) UpdateReaderFeedStreamIDs(ctx context.Context, provider string, updates map[int64]string) error {
	if len(updates) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id, streamID := range updates {
		if _, err := tx.ExecContext(ctx, `UPDATE feeds SET freshrss_stream_id = ?
			WHERE id = ? AND is_freshrss_source = 1 AND sync_provider = ?`, streamID, id, provider); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ApplyReaderArticleStatus preserves pending local edits until they are pushed.
func (db *DB) ApplyReaderArticleStatus(ctx context.Context, id int64, value bool, column string) (int, error) {
	var actions [2]SyncAction
	switch column {
	case "is_read":
		actions = [2]SyncAction{SyncActionMarkRead, SyncActionMarkUnread}
	case "is_favorite":
		actions = [2]SyncAction{SyncActionStar, SyncActionUnstar}
	default:
		return 0, fmt.Errorf("invalid reader status column")
	}
	result, err := db.ExecContext(ctx, `UPDATE articles SET `+column+` = ? WHERE id = ? AND `+column+` != ? AND NOT EXISTS (
		SELECT 1 FROM freshrss_sync_queue WHERE article_id = ? AND synced_at IS NULL AND sync_action IN (?, ?)
	)`, value, id, value, id, actions[0], actions[1])
	if err != nil {
		return 0, err
	}
	changed, err := result.RowsAffected()
	return int(changed), err
}

// RecordReaderSync stores the outcome of a completed full sync. The last
// successful time remains available when a subsequent attempt fails.
func (db *DB) RecordReaderSync(ctx context.Context, provider string, finished time.Time, failure string) error {
	timestamp := finished.Format(time.RFC3339Nano)
	if failure != "" {
		_, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO settings (key, value) VALUES (?, ?), (?, ?)`,
			provider+"_last_sync_attempt", timestamp, provider+"_last_sync_error", failure)
		return err
	}
	_, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO settings (key, value) VALUES (?, ?), (?, ?), (?, '')`,
		provider+"_last_sync_attempt", timestamp, provider+"_last_sync_time", timestamp, provider+"_last_sync_error")
	return err
}

func migrateReaderProviders(db *sql.DB) error {
	rows, err := db.Query("PRAGMA table_info(feeds)")
	if err != nil {
		return err
	}
	exists := false
	for rows.Next() {
		var cid, notnull, pk int
		var name, kind string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &kind, &notnull, &defaultValue, &pk); err != nil {
			rows.Close()
			return err
		}
		if name == "sync_provider" {
			exists = true
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if !exists {
		if _, err = tx.Exec("ALTER TABLE feeds ADD COLUMN sync_provider TEXT NOT NULL DEFAULT 'freshrss'"); err != nil {
			return err
		}
	}
	var done, legacy string
	if err = tx.QueryRow("SELECT value FROM settings WHERE key = 'reader_providers_migrated'").Scan(&done); err != nil && err != sql.ErrNoRows {
		return err
	}
	if done != "1" {
		if err = tx.QueryRow("SELECT value FROM settings WHERE key = 'freshrss_provider'").Scan(&legacy); err != nil && err != sql.ErrNoRows {
			return err
		}
		if legacy == "miniflux" {
			// Google Reader credentials cannot be converted to a native API key.
			// Keep the synced data and non-secret settings, but require the user
			// to enter an API key and explicitly re-enable Miniflux.
			for _, suffix := range []string{"server_url", "auto_sync_interval", "last_sync_time"} {
				if _, err = tx.Exec("INSERT OR REPLACE INTO settings (key, value) SELECT ?, value FROM settings WHERE key = ?", "miniflux_"+suffix, "freshrss_"+suffix); err != nil {
					return err
				}
			}
			if _, err = tx.Exec("UPDATE feeds SET sync_provider = 'miniflux' WHERE is_freshrss_source = 1"); err != nil {
				return err
			}
			if _, err = tx.Exec("UPDATE settings SET value = '' WHERE key IN ('freshrss_server_url', 'freshrss_username', 'freshrss_api_password', 'freshrss_last_sync_time')"); err != nil {
				return err
			}
			if _, err = tx.Exec("UPDATE settings SET value = 'false' WHERE key IN ('freshrss_enabled', 'freshrss_sync_on_startup', 'miniflux_enabled', 'miniflux_sync_on_startup')"); err != nil {
				return err
			}
			if _, err = tx.Exec("UPDATE settings SET value = '0' WHERE key = 'freshrss_auto_sync_interval'"); err != nil {
				return err
			}
		}
		if _, err = tx.Exec("INSERT OR REPLACE INTO settings (key,value) VALUES ('freshrss_provider','freshrss'), ('reader_providers_migrated','1')"); err != nil {
			return err
		}
	}

	// Upgrades from the Google Reader-based Miniflux implementation cannot
	// reuse its username/password. Preserve synced data, disable background
	// sync, and remove the unusable credentials once.
	var nativeMigrated string
	if err = tx.QueryRow("SELECT value FROM settings WHERE key = 'miniflux_native_migrated'").Scan(&nativeMigrated); err != nil && err != sql.ErrNoRows {
		return err
	}
	if nativeMigrated != "1" {
		var oldUsername, oldPassword, apiKey string
		if err = tx.QueryRow("SELECT COALESCE((SELECT value FROM settings WHERE key = 'miniflux_username'), '')").Scan(&oldUsername); err != nil {
			return err
		}
		if err = tx.QueryRow("SELECT COALESCE((SELECT value FROM settings WHERE key = 'miniflux_api_password'), '')").Scan(&oldPassword); err != nil {
			return err
		}
		if err = tx.QueryRow("SELECT COALESCE((SELECT value FROM settings WHERE key = 'miniflux_api_key'), '')").Scan(&apiKey); err != nil {
			return err
		}
		if (strings.TrimSpace(oldUsername) != "" || strings.TrimSpace(oldPassword) != "") && strings.TrimSpace(apiKey) == "" {
			if _, err = tx.Exec("UPDATE settings SET value = 'false' WHERE key IN ('miniflux_enabled', 'miniflux_sync_on_startup')"); err != nil {
				return err
			}
			if _, err = tx.Exec("UPDATE settings SET value = '' WHERE key IN ('miniflux_username', 'miniflux_api_password')"); err != nil {
				return err
			}
		}
		if _, err = tx.Exec("INSERT OR REPLACE INTO settings (key,value) VALUES ('miniflux_native_migrated','1')"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (db *DB) GetReaderConfig(provider string) (ReaderConfig, error) {
	cfg := ReaderConfig{Provider: provider}
	if !ValidReaderProvider(provider) {
		return cfg, fmt.Errorf("invalid reader provider")
	}
	serverURL, err := db.GetSetting(provider + "_server_url")
	cfg.ServerURL = serverURL
	if err != nil {
		return cfg, err
	}
	if provider == "miniflux" {
		apiKey, err := db.GetEncryptedSetting("miniflux_api_key")
		cfg.APIKey = apiKey
		return cfg, err
	}
	username, err := db.GetSetting(provider + "_username")
	cfg.Username = username
	if err != nil {
		return cfg, err
	}
	password, err := db.GetEncryptedSetting(provider + "_api_password")
	cfg.Password = password
	return cfg, err
}

func (db *DB) FeedSyncProvider(feedID int64) string {
	var provider string
	if err := db.QueryRow("SELECT sync_provider FROM feeds WHERE id = ? AND is_freshrss_source = 1", feedID).Scan(&provider); err != nil || !ValidReaderProvider(provider) {
		return ""
	}
	return provider
}

func (db *DB) FeedSyncEnabled(feedID int64) bool {
	provider := db.FeedSyncProvider(feedID)
	if provider == "" {
		return false
	}
	enabled, _ := db.GetSetting(provider + "_enabled")
	return enabled == "true"
}

func (db *DB) GetArticleSyncConfig(articleID int64) (ReaderConfig, error) {
	var cfg ReaderConfig
	var feedID int64
	if err := db.QueryRow("SELECT feed_id FROM articles WHERE id = ?", articleID).Scan(&feedID); err != nil {
		return cfg, err
	}
	provider := db.FeedSyncProvider(feedID)
	if !db.FeedSyncEnabled(feedID) {
		return cfg, fmt.Errorf("reader sync is disabled")
	}
	return db.GetReaderConfig(provider)
}

func (db *DB) ReaderSyncEnabled() bool {
	for _, provider := range []string{"freshrss", "miniflux"} {
		enabled, _ := db.GetSetting(provider + "_enabled")
		if enabled == "true" {
			return true
		}
	}
	return false
}

// CleanupReaderData only removes the selected provider's data, atomically.
func (db *DB) CleanupReaderData(provider string) error {
	if !ValidReaderProvider(provider) {
		return fmt.Errorf("invalid reader provider")
	}
	db.WaitForReady()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, query := range []string{
		"DELETE FROM freshrss_sync_queue WHERE article_id IN (SELECT id FROM articles WHERE feed_id IN (SELECT id FROM feeds WHERE is_freshrss_source = 1 AND sync_provider = ?))",
		"DELETE FROM article_contents WHERE article_id IN (SELECT id FROM articles WHERE feed_id IN (SELECT id FROM feeds WHERE is_freshrss_source = 1 AND sync_provider = ?))",
		"DELETE FROM articles WHERE feed_id IN (SELECT id FROM feeds WHERE is_freshrss_source = 1 AND sync_provider = ?)",
		"DELETE FROM feeds WHERE is_freshrss_source = 1 AND sync_provider = ?",
	} {
		if _, err = tx.Exec(query, provider); err != nil {
			return err
		}
	}
	return tx.Commit()
}
