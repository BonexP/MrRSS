package miniflux

import (
	"context"
	"testing"
	"time"

	"MrRSS/internal/database"
	"MrRSS/internal/models"
)

func TestFeedSyncPreservesRemovedMinifluxFeedWithLocalArticles(t *testing.T) {
	db, err := database.NewDB(":memory:")
	if err != nil {
		t.Fatalf("NewDB() error = %v", err)
	}
	defer db.Close()

	if err := db.Init(); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	feedID, err := db.AddFeed(&models.Feed{
		Title:            "Miniflux feed",
		URL:              "https://example.com/feed.xml",
		IsMinifluxSource: true,
		MinifluxFeedID:   42,
	})
	if err != nil {
		t.Fatalf("AddFeed() error = %v", err)
	}
	if err := db.SaveArticle(&models.Article{
		FeedID:      feedID,
		Title:       "Local article",
		URL:         "https://example.com/article",
		PublishedAt: time.Now(),
	}); err != nil {
		t.Fatalf("SaveArticle() error = %v", err)
	}

	syncer := NewFeedSyncService("https://miniflux.example", "test-key", db)
	if _, err := syncer.createFeedsFromServer(context.Background(), nil); err != nil {
		t.Fatalf("createFeedsFromServer() error = %v", err)
	}

	if _, err := db.GetFeedByID(feedID); err != nil {
		t.Fatalf("GetFeedByID() error = %v, want feed preserved", err)
	}
}
