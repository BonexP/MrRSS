// Package miniflux implements a small client for the Miniflux REST API v1.
package miniflux

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultTimeout   = 30 * time.Second
	maxErrorBodySize = 512
)

// Kept as a var so tests can exercise the bound without allocating a huge body.
var maxResponseSize = 32 << 20

// Client talks to a Miniflux server using its native REST API.
type Client struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

// NewClient creates a client for the given Miniflux server root URL and API key.
func NewClient(serverURL, apiKey string) (*Client, error) {
	root := strings.TrimSpace(serverURL)
	if root == "" {
		return nil, fmt.Errorf("Miniflux server URL is required")
	}
	parsed, err := url.Parse(root)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("invalid Miniflux server URL")
	}
	if parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return nil, fmt.Errorf("Miniflux server URL must not contain a query or fragment")
	}
	root = strings.TrimRight(root, "/")
	if !strings.HasSuffix(root, "/v1") {
		root += "/v1"
	}

	key := strings.TrimSpace(apiKey)
	if key == "" {
		return nil, fmt.Errorf("Miniflux API key is required")
	}

	return &Client{
		baseURL: root,
		apiKey:  key,
		httpClient: &http.Client{
			Timeout: defaultTimeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) == 0 {
					return nil
				}
				if len(via) >= 10 {
					return fmt.Errorf("too many Miniflux redirects")
				}
				origin := via[0].URL
				if req.URL.Scheme != origin.Scheme || !strings.EqualFold(req.URL.Host, origin.Host) {
					return fmt.Errorf("refusing cross-origin Miniflux redirect")
				}
				return nil
			},
		},
	}, nil
}

// User is a Miniflux user returned by /v1/me.
type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	IsAdmin  bool   `json:"is_admin"`
}

// Category is a Miniflux feed category.
type Category struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// Feed is a Miniflux subscription.
type Feed struct {
	ID       int64     `json:"id"`
	UserID   int64     `json:"user_id"`
	Title    string    `json:"title"`
	FeedURL  string    `json:"feed_url"`
	SiteURL  string    `json:"site_url"`
	Category *Category `json:"category,omitempty"`
}

// Entry is a Miniflux entry (article).
type Entry struct {
	ID          int64      `json:"id"`
	UserID      int64      `json:"user_id"`
	FeedID      int64      `json:"feed_id"`
	Title       string     `json:"title"`
	URL         string     `json:"url"`
	CommentsURL string     `json:"comments_url"`
	Author      string     `json:"author"`
	Content     string     `json:"content"`
	PublishedAt time.Time  `json:"published_at"`
	CreatedAt   time.Time  `json:"created_at"`
	ChangedAt   *time.Time `json:"changed_at,omitempty"`
	Status      string     `json:"status"`
	Starred     bool       `json:"starred"`
}

// EntriesResponse is the response from /v1/entries.
type EntriesResponse struct {
	Total   int     `json:"total"`
	Entries []Entry `json:"entries"`
}

// EntryFilter selects entries from /v1/entries.
type EntryFilter struct {
	FeedID    int64
	Status    string
	Statuses  []string
	Starred   *bool
	Limit     int
	Offset    int
	Order     string
	Direction string
	Search    string
}

type errorResponse struct {
	ErrorMessage string `json:"error_message"`
}

func (c *Client) request(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode Miniflux request: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}

	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return fmt.Errorf("create Miniflux request: %w", err)
	}
	req.Header.Set("X-Auth-Token", c.apiKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("Miniflux request %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(io.LimitReader(resp.Body, int64(maxResponseSize)+1))
	if err != nil {
		return fmt.Errorf("read Miniflux response: %w", err)
	}
	if len(payload) > maxResponseSize {
		return fmt.Errorf("Miniflux response too large (over %d bytes)", maxResponseSize)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var apiErr errorResponse
		if json.Unmarshal(payload, &apiErr) == nil && apiErr.ErrorMessage != "" {
			return fmt.Errorf("Miniflux API error (status %d): %s", resp.StatusCode, apiErr.ErrorMessage)
		}
		message := strings.TrimSpace(string(payload))
		if len(message) > maxErrorBodySize {
			message = message[:maxErrorBodySize]
		}
		return fmt.Errorf("Miniflux API error (status %d): %s", resp.StatusCode, message)
	}
	if out == nil {
		return nil
	}
	if resp.StatusCode == http.StatusNoContent || len(payload) == 0 {
		return fmt.Errorf("empty Miniflux response")
	}
	if err := json.Unmarshal(payload, out); err != nil {
		return fmt.Errorf("decode Miniflux response: %w", err)
	}
	return nil
}

// Me verifies the API key and returns the current user.
func (c *Client) Me(ctx context.Context) (*User, error) {
	var user User
	if err := c.request(ctx, http.MethodGet, "/me", nil, nil, &user); err != nil {
		return nil, err
	}
	return &user, nil
}

// GetFeeds returns all subscriptions.
func (c *Client) GetFeeds(ctx context.Context) ([]Feed, error) {
	var feeds []Feed
	if err := c.request(ctx, http.MethodGet, "/feeds", nil, nil, &feeds); err != nil {
		return nil, err
	}
	return feeds, nil
}

// GetEntries returns one page of entries matching filter.
func (c *Client) GetEntries(ctx context.Context, filter EntryFilter) (*EntriesResponse, error) {
	query := url.Values{}
	if filter.FeedID > 0 {
		query.Set("feed_id", strconv.FormatInt(filter.FeedID, 10))
	}
	if filter.Status != "" {
		query.Set("status", filter.Status)
	}
	for _, status := range filter.Statuses {
		query.Add("status", status)
	}
	if filter.Starred != nil {
		query.Set("starred", strconv.FormatBool(*filter.Starred))
	}
	if filter.Limit > 0 {
		query.Set("limit", strconv.Itoa(filter.Limit))
	}
	if filter.Offset > 0 {
		query.Set("offset", strconv.Itoa(filter.Offset))
	}
	if filter.Order != "" {
		query.Set("order", filter.Order)
	}
	if filter.Direction != "" {
		query.Set("direction", filter.Direction)
	}
	if filter.Search != "" {
		query.Set("search", filter.Search)
	}

	var result EntriesResponse
	if err := c.request(ctx, http.MethodGet, "/entries", query, nil, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// GetEntry returns a single entry by ID.
func (c *Client) GetEntry(ctx context.Context, entryID int64) (*Entry, error) {
	var entry Entry
	if err := c.request(ctx, http.MethodGet, fmt.Sprintf("/entries/%d", entryID), nil, nil, &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}

// UpdateEntries changes read status for the given entry IDs.
func (c *Client) UpdateEntries(ctx context.Context, entryIDs []int64, status string) error {
	if len(entryIDs) == 0 {
		return nil
	}
	if status != "read" && status != "unread" {
		return fmt.Errorf("invalid Miniflux entry status %q", status)
	}
	payload := struct {
		EntryIDs []int64 `json:"entry_ids"`
		Status   string  `json:"status"`
	}{
		EntryIDs: entryIDs,
		Status:   status,
	}
	return c.request(ctx, http.MethodPut, "/entries", nil, payload, nil)
}

// ToggleBookmark toggles the bookmark (favorite) state of one entry.
func (c *Client) ToggleBookmark(ctx context.Context, entryID int64) error {
	return c.request(ctx, http.MethodPut, fmt.Sprintf("/entries/%d/bookmark", entryID), nil, nil, nil)
}
