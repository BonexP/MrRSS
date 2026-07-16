package database

import (
	"testing"

	"MrRSS/internal/models"
)

func TestAddFeedKeepsLocalAndMinifluxSourcesSeparate(t *testing.T) {
	db, err := NewDB(":memory:")
	if err != nil {
		t.Fatalf("NewDB() error = %v", err)
	}
	defer db.Close()

	if err := db.Init(); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	url := "https://example.com/feed.xml"
	localID, err := db.AddFeed(&models.Feed{Title: "Local", URL: url})
	if err != nil {
		t.Fatalf("AddFeed(local) error = %v", err)
	}

	minifluxID, err := db.AddFeed(&models.Feed{
		Title:            "Miniflux",
		URL:              url,
		IsMinifluxSource: true,
		MinifluxFeedID:   42,
	})
	if err != nil {
		t.Fatalf("AddFeed(miniflux) error = %v", err)
	}

	if minifluxID == localID {
		t.Fatalf("Miniflux feed reused local feed ID %d", localID)
	}

	feeds, err := db.GetFeeds()
	if err != nil {
		t.Fatalf("GetFeeds() error = %v", err)
	}
	if len(feeds) != 2 {
		t.Fatalf("GetFeeds() returned %d feeds, want 2", len(feeds))
	}

	for _, feed := range feeds {
		if feed.ID == localID && feed.IsMinifluxSource {
			t.Fatalf("local feed was converted to a Miniflux source")
		}
	}
}

func TestAddFeedUpdatesOnlyTheMatchingSource(t *testing.T) {
	db, err := NewDB(":memory:")
	if err != nil {
		t.Fatalf("NewDB() error = %v", err)
	}
	defer db.Close()

	if err := db.Init(); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	url := "https://example.com/feed.xml"
	for _, feed := range []*models.Feed{
		{Title: "Local", URL: url},
		{Title: "FreshRSS", URL: url, IsFreshRSSSource: true},
		{Title: "Miniflux", URL: url, IsMinifluxSource: true, MinifluxFeedID: 42},
	} {
		if _, err := db.AddFeed(feed); err != nil {
			t.Fatalf("AddFeed(%q) error = %v", feed.Title, err)
		}
	}

	if _, err := db.AddFeed(&models.Feed{
		Title:            "Miniflux updated",
		URL:              url,
		IsMinifluxSource: true,
		MinifluxFeedID:   77,
	}); err != nil {
		t.Fatalf("AddFeed(updated Miniflux) error = %v", err)
	}

	feeds, err := db.GetFeeds()
	if err != nil {
		t.Fatalf("GetFeeds() error = %v", err)
	}
	if len(feeds) != 3 {
		t.Fatalf("GetFeeds() returned %d feeds, want 3", len(feeds))
	}
	for _, feed := range feeds {
		if feed.IsMinifluxSource && (feed.Title != "Miniflux updated" || feed.MinifluxFeedID != 77) {
			t.Fatalf("Miniflux feed was not updated correctly: %#v", feed)
		}
	}
}

func TestAdditionalMigrationsPreserveExistingDuplicateFeeds(t *testing.T) {
	db, err := NewDB(":memory:")
	if err != nil {
		t.Fatalf("NewDB() error = %v", err)
	}
	defer db.Close()

	if err := db.Init(); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	if _, err := db.Exec("DROP INDEX IF EXISTS uq_feeds_url_source"); err != nil {
		t.Fatalf("Drop unique source index error = %v", err)
	}

	for _, title := range []string{"First", "Second"} {
		if _, err := db.Exec("INSERT INTO feeds (title, url) VALUES (?, ?)", title, "https://example.com/feed.xml"); err != nil {
			t.Fatalf("insert duplicate feed %q error = %v", title, err)
		}
	}

	if err := applyAdditionalMigrations(db); err != nil {
		t.Fatalf("applyAdditionalMigrations() error = %v", err)
	}

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM feeds WHERE url = ?", "https://example.com/feed.xml").Scan(&count); err != nil {
		t.Fatalf("count duplicate feeds error = %v", err)
	}
	if count != 2 {
		t.Fatalf("migration retained %d duplicate feeds, want 2", count)
	}
}
