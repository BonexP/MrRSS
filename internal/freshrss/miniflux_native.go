package freshrss

import (
	"context"
	"fmt"
	"strconv"

	"MrRSS/internal/database"
	miniflux "MrRSS/internal/miniflux"
)

// readerClient is the transport surface used by BidirectionalSyncService.
type readerClient interface {
	Login(context.Context) error
	GetSubscriptions(context.Context) ([]Subscription, error)
	GetStreamContents(context.Context, string, []string, int, string) (*StreamContentsResult, error)
	MarkAsReadBatch(context.Context, []string) error
	MarkAsUnreadBatch(context.Context, []string) error
	StarBatch(context.Context, []string) error
	UnstarBatch(context.Context, []string) error
}

var _ readerClient = (*Client)(nil)
var _ readerClient = (*nativeMinifluxClient)(nil)

// NewReaderSyncService creates the reader-specific sync implementation.
func NewReaderSyncService(cfg database.ReaderConfig, db *database.DB) (*BidirectionalSyncService, error) {
	if cfg.Provider == "miniflux" {
		client, err := miniflux.NewClient(cfg.ServerURL, cfg.APIKey)
		if err != nil {
			return nil, err
		}
		return &BidirectionalSyncService{
			client:   &nativeMinifluxClient{client: client},
			db:       db,
			provider: "miniflux",
		}, nil
	}
	return NewBidirectionalSyncService(cfg.ServerURL, cfg.Username, cfg.Password, db), nil
}

type nativeMinifluxClient struct {
	client *miniflux.Client
}

func (c *nativeMinifluxClient) Login(ctx context.Context) error {
	if _, err := c.client.Me(ctx); err != nil {
		return fmt.Errorf("Miniflux login failed: %w", err)
	}
	return nil
}

func (c *nativeMinifluxClient) GetSubscriptions(ctx context.Context) ([]Subscription, error) {
	feeds, err := c.client.GetFeeds(ctx)
	if err != nil {
		return nil, err
	}
	subscriptions := make([]Subscription, 0, len(feeds))
	for _, feed := range feeds {
		sub := Subscription{
			ID:    strconv.FormatInt(feed.ID, 10),
			Title: feed.Title,
			URL:   feed.FeedURL,
		}
		if feed.Category != nil && feed.Category.Title != "" {
			sub.Categories = []Category{{
				ID:    "user/-/label/" + feed.Category.Title,
				Label: feed.Category.Title,
			}}
		}
		subscriptions = append(subscriptions, sub)
	}
	return subscriptions, nil
}

func (c *nativeMinifluxClient) GetStreamContents(ctx context.Context, streamID string, _ []string, maxItems int, continuationToken string) (*StreamContentsResult, error) {
	offset := 0
	if continuationToken != "" {
		parsed, err := strconv.Atoi(continuationToken)
		if err != nil || parsed < 0 {
			return nil, fmt.Errorf("invalid Miniflux continuation token %q", continuationToken)
		}
		offset = parsed
	}
	limit := 100
	if maxItems > 0 && maxItems < limit {
		limit = maxItems
	}

	filter := miniflux.EntryFilter{
		Limit:     limit,
		Offset:    offset,
		Order:     "published_at",
		Direction: "desc",
	}
	switch streamID {
	case TagRead:
		filter.Status = "read"
	case TagStarred:
		starred := true
		filter.Starred = &starred
		filter.Statuses = []string{"read", "unread"}
	case "", "user/-/state/com.google/reading-list":
		filter.Statuses = []string{"read", "unread"}
	default:
		feedID, err := strconv.ParseInt(streamID, 10, 64)
		if err != nil || feedID <= 0 {
			return nil, fmt.Errorf("unsupported Miniflux stream %q", streamID)
		}
		filter.FeedID = feedID
		filter.Statuses = []string{"read", "unread"}
	}

	response, err := c.client.GetEntries(ctx, filter)
	if err != nil {
		return nil, err
	}
	items := make([]Article, 0, len(response.Entries))
	for _, entry := range response.Entries {
		articleURL := entry.URL
		if articleURL == "" {
			articleURL = fmt.Sprintf("miniflux://entry/%d", entry.ID)
		}
		updated := entry.CreatedAt
		if entry.ChangedAt != nil {
			updated = *entry.ChangedAt
		}
		article := Article{
			ID:             strconv.FormatInt(entry.ID, 10),
			Title:          entry.Title,
			URL:            articleURL,
			Content:        entry.Content,
			Published:      entry.PublishedAt,
			Updated:        updated,
			Author:         entry.Author,
			OriginStreamID: strconv.FormatInt(entry.FeedID, 10),
		}
		if entry.Status == "read" {
			article.Categories = append(article.Categories, TagRead)
		}
		if entry.Starred {
			article.Categories = append(article.Categories, TagStarred)
		}
		items = append(items, article)
	}
	next := ""
	if len(response.Entries) > 0 && offset+len(response.Entries) < response.Total {
		next = strconv.Itoa(offset + len(response.Entries))
	}
	var updated int64
	if len(items) > 0 && !items[0].Updated.IsZero() {
		updated = items[0].Updated.Unix()
	}
	return &StreamContentsResult{
		Items:        items,
		Continuation: next,
		Updated:      updated,
		pageSize:     limit,
	}, nil
}

func parseMinifluxEntryIDs(itemIDs []string) ([]int64, error) {
	ids := make([]int64, 0, len(itemIDs))
	for _, raw := range itemIDs {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("invalid Miniflux entry ID %q", raw)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (c *nativeMinifluxClient) MarkAsReadBatch(ctx context.Context, itemIDs []string) error {
	ids, err := parseMinifluxEntryIDs(itemIDs)
	if err != nil {
		return err
	}
	return c.client.UpdateEntries(ctx, ids, "read")
}

func (c *nativeMinifluxClient) MarkAsUnreadBatch(ctx context.Context, itemIDs []string) error {
	ids, err := parseMinifluxEntryIDs(itemIDs)
	if err != nil {
		return err
	}
	return c.client.UpdateEntries(ctx, ids, "unread")
}

func (c *nativeMinifluxClient) StarBatch(ctx context.Context, itemIDs []string) error {
	return c.setStarred(ctx, itemIDs, true)
}

func (c *nativeMinifluxClient) UnstarBatch(ctx context.Context, itemIDs []string) error {
	return c.setStarred(ctx, itemIDs, false)
}

func (c *nativeMinifluxClient) setStarred(ctx context.Context, itemIDs []string, starred bool) error {
	ids, err := parseMinifluxEntryIDs(itemIDs)
	if err != nil {
		return err
	}
	for _, id := range ids {
		entry, err := c.client.GetEntry(ctx, id)
		if err != nil {
			return fmt.Errorf("get Miniflux entry %d: %w", id, err)
		}
		if entry.Starred == starred {
			continue
		}
		if err := c.client.ToggleBookmark(ctx, id); err != nil {
			return fmt.Errorf("set Miniflux entry %d starred=%t: %w", id, starred, err)
		}
	}
	return nil
}
