package miniflux

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"MrRSS/internal/database"
	"MrRSS/internal/models"
)

// FeedSyncService synchronizes only the feed list from Miniflux.
// Article data is browsed via proxy — no article storage is performed.
type FeedSyncService struct {
	mu     sync.Mutex
	client *Client
	db     *database.DB
}

// NewFeedSyncService creates a Miniflux feed list sync service.
func NewFeedSyncService(serverURL, apiKey string, db *database.DB) *FeedSyncService {
	return &FeedSyncService{
		client: NewClient(serverURL, apiKey),
		db:     db,
	}
}

// SyncFeeds syncs the feed list from Miniflux to the local feeds table.
// Returns the number of feeds created/updated/deleted.
func (s *FeedSyncService) SyncFeeds(ctx context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.client.TestConnection(ctx); err != nil {
		return 0, fmt.Errorf("connection failed: %w", err)
	}

	feeds, err := s.client.GetFeeds(ctx)
	if err != nil {
		return 0, fmt.Errorf("get feeds: %w", err)
	}

	if len(feeds) == 0 {
		log.Printf("[Miniflux FeedSync] No feeds from server")
		return 0, nil
	}

	log.Printf("[Miniflux FeedSync] Syncing %d feeds from server", len(feeds))
	count, err := s.createFeedsFromServer(ctx, feeds)
	if err != nil {
		return 0, fmt.Errorf("create feeds: %w", err)
	}

	log.Printf("[Miniflux FeedSync] %d feeds synced", count)
	return count, nil
}

// createFeedsFromServer creates/updates/deletes local feeds from Miniflux subscriptions.
func (s *FeedSyncService) createFeedsFromServer(ctx context.Context, feeds []Feed) (int, error) {
	feedsCreated := 0

	existingFeeds, err := s.db.GetFeeds()
	if err != nil {
		log.Printf("[Miniflux] Warning: Failed to get existing feeds: %v", err)
	}

	type feedKey struct {
		URL              string
		IsMinifluxSource bool
	}
	feedMap := make(map[feedKey]*models.Feed)
	titleMap := make(map[string]int64)
	categoryMap := make(map[string][]*models.Feed)

	for i := range existingFeeds {
		key := feedKey{
			URL:              existingFeeds[i].URL,
			IsMinifluxSource: existingFeeds[i].IsMinifluxSource,
		}
		feedMap[key] = &existingFeeds[i]
		titleMap[existingFeeds[i].Title] = existingFeeds[i].ID
		category := existingFeeds[i].Category
		if category != "" {
			categoryMap[category] = append(categoryMap[category], &existingFeeds[i])
		}
	}

	generateMinifluxCategoryName := func(originalCategory string) string {
		feeds := categoryMap[originalCategory]
		if len(feeds) == 0 {
			return originalCategory
		}
		allMiniflux := true
		for _, feed := range feeds {
			if !feed.IsMinifluxSource {
				allMiniflux = false
				break
			}
		}
		if allMiniflux {
			return originalCategory
		}

		newCategory := originalCategory + " (Miniflux)"
		counter := 1
		for {
			if _, exists := categoryMap[newCategory]; !exists {
				break
			}
			newCategory = fmt.Sprintf("%s (Miniflux %d)", originalCategory, counter)
			counter++
		}
		log.Printf("[Miniflux Category Conflict] Renaming category '%s' to '%s'", originalCategory, newCategory)
		return newCategory
	}

	for _, feed := range feeds {
		feedURL := feed.FeedURL

		category := ""
		if feed.Category != nil && feed.Category.Title != "" {
			category = generateMinifluxCategoryName(feed.Category.Title)
		}

		feedTitle := feed.Title
		if existingID, exists := titleMap[feedTitle]; exists {
			titleConflict := true
			for _, ef := range existingFeeds {
				if ef.ID == existingID && ef.URL == feedURL {
					titleConflict = false
					break
				}
			}
			if titleConflict {
				feedTitle = feedTitle + " (Miniflux)"
				log.Printf("[Miniflux Title Conflict] Adjusted title to '%s'", feedTitle)
			}
		}

		key := feedKey{URL: feedURL, IsMinifluxSource: true}
		if existingFeed, exists := feedMap[key]; exists {
			needsUpdate := false
			if existingFeed.Title != feedTitle {
				needsUpdate = true
			}
			if category != "" && existingFeed.Category != category {
				needsUpdate = true
			}
			if existingFeed.MinifluxFeedID != feed.ID {
				needsUpdate = true
			}

			if needsUpdate {
				updateCategory := existingFeed.Category
				if category != "" {
					updateCategory = category
				}

				err := s.db.UpdateFeed(
					existingFeed.ID, feedTitle, existingFeed.URL, updateCategory,
					existingFeed.ScriptPath, existingFeed.HideFromTimeline,
					existingFeed.ProxyURL, existingFeed.ProxyEnabled,
					existingFeed.RefreshInterval, existingFeed.IsImageMode,
					existingFeed.Type, existingFeed.XPathItem, existingFeed.XPathItemTitle,
					existingFeed.XPathItemContent, existingFeed.XPathItemUri,
					existingFeed.XPathItemAuthor, existingFeed.XPathItemTimestamp,
					existingFeed.XPathItemTimeFormat, existingFeed.XPathItemThumbnail,
					existingFeed.XPathItemCategories, existingFeed.XPathItemUid,
					existingFeed.ArticleViewMode, existingFeed.AutoExpandContent,
					existingFeed.EmailAddress, existingFeed.EmailIMAPServer,
					existingFeed.EmailUsername, existingFeed.EmailPassword,
					existingFeed.EmailFolder, existingFeed.EmailIMAPPort,
				)
				if err != nil {
					log.Printf("[Miniflux] Warning: Failed to update feed %s: %v", feedURL, err)
				} else {
					_ = s.db.UpdateMinifluxFeedID(existingFeed.ID, feed.ID)
					feedsCreated++
					log.Printf("[Miniflux] Updated feed '%s'", feedTitle)
				}
			}
			continue
		}

		newFeed := &models.Feed{
			URL:              feedURL,
			Title:            feedTitle,
			Link:             feed.SiteURL,
			Description:      "",
			Category:         category,
			IsMinifluxSource: true,
			MinifluxFeedID:   feed.ID,
		}

		newFeedID, err := s.db.AddFeed(newFeed)
		if err != nil {
			log.Printf("[Miniflux] Warning: Failed to create feed %s: %v", feedURL, err)
		} else {
			_ = s.db.UpdateMinifluxFeedID(newFeedID, feed.ID)
			feedsCreated++
			log.Printf("[Miniflux] Created feed '%s'", feedTitle)
		}
	}

	// Delete local Miniflux feeds that no longer exist on server
	remoteFeedURLs := make(map[string]bool)
	for _, feed := range feeds {
		remoteFeedURLs[feed.FeedURL] = true
	}

	for _, feed := range existingFeeds {
		if feed.IsMinifluxSource {
			if !remoteFeedURLs[feed.URL] {
				var articleCount int
				if err := s.db.QueryRow("SELECT COUNT(*) FROM articles WHERE feed_id = ?", feed.ID).Scan(&articleCount); err != nil {
					log.Printf("[Miniflux] Warning: Failed to check local articles for feed '%s': %v", feed.Title, err)
					continue
				}
				if articleCount > 0 {
					log.Printf("[Miniflux] Keeping removed feed '%s' because it has %d local articles", feed.Title, articleCount)
					continue
				}

				log.Printf("[Miniflux] Deleting local Miniflux feed '%s' (removed from server)", feed.Title)
				err := s.db.DeleteFeed(feed.ID)
				if err != nil {
					log.Printf("[Miniflux] Warning: Failed to delete feed '%s': %v", feed.Title, err)
				} else {
					feedsCreated++
				}
			}
		}
	}

	return feedsCreated, nil
}

// SyncResult represents the result of a feed list sync.
type SyncResult struct {
	FeedsSynced  int
	Duration     time.Duration
	LastSyncTime time.Time
	SessionErr   error
}

// Sync performs a full feed list sync and returns structured result.
func (s *FeedSyncService) Sync(ctx context.Context) *SyncResult {
	result := &SyncResult{
		LastSyncTime: time.Now(),
	}
	startTime := time.Now()
	defer func() { result.Duration = time.Since(startTime) }()

	count, err := s.SyncFeeds(ctx)
	if err != nil {
		result.SessionErr = err
		return result
	}

	result.FeedsSynced = count
	return result
}
