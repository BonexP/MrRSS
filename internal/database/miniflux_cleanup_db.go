package database

import (
	"log"
)

// CleanupMinifluxData removes all Miniflux-related feeds and articles.
// This should be called when Miniflux integration is disabled.
func (db *DB) CleanupMinifluxData() error {
	db.WaitForReady()

	log.Printf("[Miniflux Cleanup] Starting cleanup of Miniflux data...")

	// Step 1: Delete article_contents for Miniflux feeds
	_, err := db.Exec(`DELETE FROM article_contents WHERE article_id IN (
		SELECT id FROM articles WHERE feed_id IN (
			SELECT id FROM feeds WHERE is_miniflux_source = 1
		)
	)`)
	if err != nil {
		log.Printf("[Miniflux Cleanup] Error deleting article contents: %v", err)
	} else {
		log.Printf("[Miniflux Cleanup] Deleted article contents for Miniflux feeds")
	}

	// Step 2: Delete all articles from Miniflux feeds
	result, err := db.Exec(`DELETE FROM articles WHERE feed_id IN (
		SELECT id FROM feeds WHERE is_miniflux_source = 1
	)`)
	if err != nil {
		log.Printf("[Miniflux Cleanup] Error deleting articles: %v", err)
		return err
	}

	rowsAffected, _ := result.RowsAffected()
	log.Printf("[Miniflux Cleanup] Deleted %d articles from Miniflux feeds", rowsAffected)

	// Step 3: Delete all Miniflux feeds
	result, err = db.Exec("DELETE FROM feeds WHERE is_miniflux_source = 1")
	if err != nil {
		log.Printf("[Miniflux Cleanup] Error deleting feeds: %v", err)
		return err
	}

	rowsAffected, _ = result.RowsAffected()
	log.Printf("[Miniflux Cleanup] Deleted %d Miniflux feeds", rowsAffected)

	log.Printf("[Miniflux Cleanup] Completed successfully")

	return nil
}
