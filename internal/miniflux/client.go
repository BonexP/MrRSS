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

	"MrRSS/internal/logging"
)

// Client is a Miniflux REST API v1 client
type Client struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
	userID     int64
}

// NewClient creates a new Miniflux API client
func NewClient(serverURL, apiKey string) *Client {
	baseURL := strings.TrimRight(serverURL, "/")
	if !strings.HasSuffix(baseURL, "/v1") {
		baseURL += "/v1"
	}

	return &Client{
		baseURL: baseURL,
		apiKey:  apiKey,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

func (c *Client) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, fmt.Errorf("create request failed: %w", err)
	}
	req.Header.Set("X-Auth-Token", c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	if requestID := logging.RequestIDFromContext(ctx); requestID != "" {
		req.Header.Set(logging.RequestIDHeader, requestID)
	}
	return req, nil
}

func (c *Client) do(req *http.Request, result interface{}) error {
	start := time.Now()
	resp, err := c.httpClient.Do(req)
	if err != nil {
		logError(req.Context(), "remote request failed",
			"operation", "remote_request",
			"method", req.Method,
			"path", req.URL.EscapedPath(),
			"duration_ms", time.Since(start).Milliseconds(),
			"error", err,
		)
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	duration := time.Since(start)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		logError(req.Context(), "remote response read failed",
			"operation", "remote_request",
			"method", req.Method,
			"path", req.URL.EscapedPath(),
			"status", resp.StatusCode,
			"duration_ms", duration.Milliseconds(),
			"error", err,
		)
		return fmt.Errorf("read response failed: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		logError(req.Context(), "remote request returned error",
			"operation", "remote_request",
			"method", req.Method,
			"path", req.URL.EscapedPath(),
			"status", resp.StatusCode,
			"duration_ms", duration.Milliseconds(),
		)
		var errResp ErrorResponse
		if json.Unmarshal(body, &errResp) == nil && errResp.ErrorMessage != "" {
			return fmt.Errorf("Miniflux API error (status %d): %s", resp.StatusCode, errResp.ErrorMessage)
		}
		return fmt.Errorf("Miniflux API error (status %d): %s", resp.StatusCode, string(body))
	}

	if result != nil {
		if err := json.Unmarshal(body, result); err != nil {
			logError(req.Context(), "remote response parse failed",
				"operation", "remote_request",
				"method", req.Method,
				"path", req.URL.EscapedPath(),
				"status", resp.StatusCode,
				"duration_ms", duration.Milliseconds(),
				"error", err,
			)
			return fmt.Errorf("parse response failed: %w", err)
		}
	}

	logDebug(req.Context(), "remote request completed",
		"operation", "remote_request",
		"method", req.Method,
		"path", req.URL.EscapedPath(),
		"status", resp.StatusCode,
		"duration_ms", duration.Milliseconds(),
	)
	return nil
}

func (c *Client) doRaw(req *http.Request) ([]byte, error) {
	start := time.Now()
	resp, err := c.httpClient.Do(req)
	if err != nil {
		logError(req.Context(), "remote raw request failed",
			"operation", "remote_request",
			"method", req.Method,
			"path", req.URL.EscapedPath(),
			"duration_ms", time.Since(start).Milliseconds(),
			"error", err,
		)
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	duration := time.Since(start)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		logError(req.Context(), "remote raw response read failed",
			"operation", "remote_request",
			"method", req.Method,
			"path", req.URL.EscapedPath(),
			"status", resp.StatusCode,
			"duration_ms", duration.Milliseconds(),
			"error", err,
		)
		return nil, fmt.Errorf("read response failed: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		logError(req.Context(), "remote raw request returned error",
			"operation", "remote_request",
			"method", req.Method,
			"path", req.URL.EscapedPath(),
			"status", resp.StatusCode,
			"duration_ms", duration.Milliseconds(),
		)
		var errResp ErrorResponse
		if json.Unmarshal(body, &errResp) == nil && errResp.ErrorMessage != "" {
			return nil, fmt.Errorf("Miniflux API error (status %d): %s", resp.StatusCode, errResp.ErrorMessage)
		}
		return nil, fmt.Errorf("Miniflux API error (status %d): %s", resp.StatusCode, string(body))
	}

	logDebug(req.Context(), "remote raw request completed",
		"operation", "remote_request",
		"method", req.Method,
		"path", req.URL.EscapedPath(),
		"status", resp.StatusCode,
		"duration_ms", duration.Milliseconds(),
	)
	return body, nil
}

// ============================================================================
// Data Types
// ============================================================================

// ErrorResponse represents a Miniflux API error
type ErrorResponse struct {
	ErrorMessage string `json:"error_message"`
}

// User represents a Miniflux user
type User struct {
	ID                 int64      `json:"id"`
	Username           string     `json:"username"`
	IsAdmin            bool       `json:"is_admin"`
	Theme              string     `json:"theme"`
	Language           string     `json:"language"`
	Timezone           string     `json:"timezone"`
	EntrySortDirection string     `json:"entry_sorting_direction"`
	Stylesheet         string     `json:"stylesheet"`
	GoogleID           string     `json:"google_id"`
	OpenIDConnectID    string     `json:"openid_connect_id"`
	EntriesPerPage     int        `json:"entries_per_page"`
	KeyboardShortcuts  bool       `json:"keyboard_shortcuts"`
	ShowReadingTime    bool       `json:"show_reading_time"`
	EntrySwipe         bool       `json:"entry_swipe"`
	LastLoginAt        *time.Time `json:"last_login_at,omitempty"`
}

// UserCreateRequest is the request body for creating a user
type UserCreateRequest struct {
	Username        string `json:"username"`
	Password        string `json:"password"`
	IsAdmin         bool   `json:"is_admin"`
	GoogleID        string `json:"google_id,omitempty"`
	OpenIDConnectID string `json:"openid_connect_id,omitempty"`
}

// UserUpdateRequest is the request body for updating a user
type UserUpdateRequest struct {
	Username           *string `json:"username,omitempty"`
	Password           *string `json:"password,omitempty"`
	IsAdmin            *bool   `json:"is_admin,omitempty"`
	Theme              *string `json:"theme,omitempty"`
	Language           *string `json:"language,omitempty"`
	Timezone           *string `json:"timezone,omitempty"`
	EntrySortDirection *string `json:"entry_sorting_direction,omitempty"`
	Stylesheet         *string `json:"stylesheet,omitempty"`
	GoogleID           *string `json:"google_id,omitempty"`
	OpenIDConnectID    *string `json:"openid_connect_id,omitempty"`
	EntriesPerPage     *int    `json:"entries_per_page,omitempty"`
	KeyboardShortcuts  *bool   `json:"keyboard_shortcuts,omitempty"`
	ShowReadingTime    *bool   `json:"show_reading_time,omitempty"`
	EntrySwipe         *bool   `json:"entry_swipe,omitempty"`
}

// Feed represents a Miniflux feed
type Feed struct {
	ID                  int64      `json:"id"`
	UserID              int64      `json:"user_id"`
	Title               string     `json:"title"`
	FeedURL             string     `json:"feed_url"`
	SiteURL             string     `json:"site_url"`
	CheckedAt           *time.Time `json:"checked_at,omitempty"`
	EtagHeader          string     `json:"etag_header"`
	LastModifiedHeader  string     `json:"last_modified_header"`
	ParsingErrorMessage string     `json:"parsing_error_message"`
	ParsingErrorCount   int        `json:"parsing_error_count"`
	ScraperRules        string     `json:"scraper_rules"`
	RewriteRules        string     `json:"rewrite_rules"`
	Crawler             bool       `json:"crawler"`
	BlocklistRules      string     `json:"blocklist_rules"`
	KeeplistRules       string     `json:"keeplist_rules"`
	UserAgent           string     `json:"user_agent"`
	Username            string     `json:"username"`
	Password            string     `json:"password"`
	Disabled            bool       `json:"disabled"`
	IgnoreHTTPCache     bool       `json:"ignore_http_cache"`
	FetchViaProxy       bool       `json:"fetch_via_proxy"`
	Category            *Category  `json:"category,omitempty"`
	Icon                *FeedIcon  `json:"icon,omitempty"`
}

// FeedCreateRequest is the request body for creating a feed
type FeedCreateRequest struct {
	FeedURL         string `json:"feed_url"`
	CategoryID      int64  `json:"category_id"`
	Username        string `json:"username,omitempty"`
	Password        string `json:"password,omitempty"`
	Crawler         *bool  `json:"crawler,omitempty"`
	UserAgent       string `json:"user_agent,omitempty"`
	ScraperRules    string `json:"scraper_rules,omitempty"`
	RewriteRules    string `json:"rewrite_rules,omitempty"`
	BlocklistRules  string `json:"blocklist_rules,omitempty"`
	KeeplistRules   string `json:"keeplist_rules,omitempty"`
	Disabled        *bool  `json:"disabled,omitempty"`
	IgnoreHTTPCache *bool  `json:"ignore_http_cache,omitempty"`
	FetchViaProxy   *bool  `json:"fetch_via_proxy,omitempty"`
}

// FeedCreateResponse is the response from creating a feed
type FeedCreateResponse struct {
	FeedID int64 `json:"feed_id"`
}

// FeedUpdateRequest is the request body for updating a feed
type FeedUpdateRequest struct {
	FeedURL         *string `json:"feed_url,omitempty"`
	SiteURL         *string `json:"site_url,omitempty"`
	Title           *string `json:"title,omitempty"`
	CategoryID      *int64  `json:"category_id,omitempty"`
	ScraperRules    *string `json:"scraper_rules,omitempty"`
	RewriteRules    *string `json:"rewrite_rules,omitempty"`
	BlocklistRules  *string `json:"blocklist_rules,omitempty"`
	KeeplistRules   *string `json:"keeplist_rules,omitempty"`
	Crawler         *bool   `json:"crawler,omitempty"`
	UserAgent       *string `json:"user_agent,omitempty"`
	Username        *string `json:"username,omitempty"`
	Password        *string `json:"password,omitempty"`
	Disabled        *bool   `json:"disabled,omitempty"`
	IgnoreHTTPCache *bool   `json:"ignore_http_cache,omitempty"`
	FetchViaProxy   *bool   `json:"fetch_via_proxy,omitempty"`
}

// FeedIcon represents a Miniflux feed icon
type FeedIcon struct {
	ID       int64  `json:"id"`
	FeedID   int64  `json:"feed_id"`
	IconID   int64  `json:"icon_id"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
}

// Category represents a Miniflux category
type Category struct {
	ID           int64  `json:"id"`
	UserID       int64  `json:"user_id,omitempty"`
	Title        string `json:"title"`
	FeedCount    int    `json:"feed_count,omitempty"`
	TotalUnread  int    `json:"total_unread,omitempty"`
	HideGlobally bool   `json:"hide_globally,omitempty"`
}

// CategoryRequest is the request body for creating/updating a category
type CategoryRequest struct {
	Title        string `json:"title,omitempty"`
	HideGlobally *bool  `json:"hide_globally,omitempty"`
}

// Entry represents a Miniflux entry (article)
type Entry struct {
	ID          int64       `json:"id"`
	UserID      int64       `json:"user_id"`
	FeedID      int64       `json:"feed_id"`
	Title       string      `json:"title"`
	URL         string      `json:"url"`
	CommentsURL string      `json:"comments_url"`
	Author      string      `json:"author"`
	Content     string      `json:"content,omitempty"`
	Hash        string      `json:"hash"`
	PublishedAt time.Time   `json:"published_at"`
	CreatedAt   time.Time   `json:"created_at"`
	ChangedAt   *time.Time  `json:"changed_at,omitempty"`
	Status      string      `json:"status"`
	ShareCode   string      `json:"share_code"`
	Starred     bool        `json:"starred"`
	ReadingTime int         `json:"reading_time"`
	Enclosures  []Enclosure `json:"enclosures,omitempty"`
	Feed        *Feed       `json:"feed,omitempty"`
	Tags        []string    `json:"tags,omitempty"`
}

// Enclosure represents a media enclosure
type Enclosure struct {
	ID               int64  `json:"id"`
	UserID           int64  `json:"user_id"`
	EntryID          int64  `json:"entry_id"`
	URL              string `json:"url"`
	MimeType         string `json:"mime_type"`
	Size             int64  `json:"size"`
	MediaProgression int64  `json:"media_progression"`
}

// EntriesResponse is the response from the entries API
type EntriesResponse struct {
	Total   int     `json:"total"`
	Entries []Entry `json:"entries"`
}

// EntryIDsResponse is the response from the entry IDs API
type EntryIDsResponse struct {
	Total    int     `json:"total"`
	EntryIDs []int64 `json:"entry_ids"`
}

// EntryUpdateRequest is the request body for bulk-updating entries
type EntryUpdateRequest struct {
	EntryIDs []int64 `json:"entry_ids"`
	Status   string  `json:"status,omitempty"`
	Starred  *bool   `json:"starred,omitempty"`
}

// EntryUpdateSingleRequest is the request body for updating a single entry
type EntryUpdateSingleRequest struct {
	Title   string `json:"title,omitempty"`
	Content string `json:"content,omitempty"`
}

// ImportEntryRequest is the request body for importing an entry
type ImportEntryRequest struct {
	Title       string   `json:"title,omitempty"`
	URL         string   `json:"url"`
	Author      string   `json:"author,omitempty"`
	Content     string   `json:"content,omitempty"`
	PublishedAt int64    `json:"published_at,omitempty"`
	Status      string   `json:"status,omitempty"`
	Starred     bool     `json:"starred,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	ExternalID  string   `json:"external_id,omitempty"`
	CommentsURL string   `json:"comments_url,omitempty"`
}

// ImportEntryResponse is the response from importing an entry
type ImportEntryResponse struct {
	ID int64 `json:"id"`
}

// DiscoverRequest is the request body for discovering subscriptions
type DiscoverRequest struct {
	URL           string `json:"url"`
	Username      string `json:"username,omitempty"`
	Password      string `json:"password,omitempty"`
	UserAgent     string `json:"user_agent,omitempty"`
	FetchViaProxy bool   `json:"fetch_via_proxy,omitempty"`
}

// DiscoverResult represents a discovered subscription
type DiscoverResult struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	Type  string `json:"type"`
}

// CountersResponse is the response from the counters API
type CountersResponse struct {
	Reads   map[string]int `json:"reads"`
	Unreads map[string]int `json:"unreads"`
}

// VersionInfo represents Miniflux version information
type VersionInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"build_date"`
	GoVersion string `json:"go_version"`
	Compiler  string `json:"compiler"`
	Arch      string `json:"arch"`
	OS        string `json:"os"`
}

// APIKey represents a Miniflux API key
type APIKey struct {
	ID          int64      `json:"id"`
	UserID      int64      `json:"user_id"`
	Description string     `json:"description"`
	Token       string     `json:"token"`
	CreatedAt   *time.Time `json:"created_at,omitempty"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
}

// APIKeyCreateRequest is the request body for creating an API key
type APIKeyCreateRequest struct {
	Description string `json:"description"`
}

// OPMLImportResponse is the response from OPML import
type OPMLImportResponse struct {
	Message string `json:"message"`
}

// FetchContentResponse is the response from fetch-content
type FetchContentResponse struct {
	Content string `json:"content"`
}

// EntryFilter represents filter parameters for GetEntries
type EntryFilter struct {
	FeedID          int64
	CategoryID      int64
	Status          string
	Statuses        []string
	Starred         *bool
	Limit           int
	Offset          int
	Direction       string
	Order           string
	Search          string
	Before          *int64
	After           *int64
	PublishedBefore *int64
	PublishedAfter  *int64
	ChangedBefore   *int64
	ChangedAfter    *int64
	BeforeEntryID   *int64
	AfterEntryID    int64
	GloballyVisible *bool
}

func buildEntryFilterParams(filter EntryFilter) string {
	params := url.Values{}
	if filter.FeedID > 0 {
		params.Set("feed_id", strconv.FormatInt(filter.FeedID, 10))
	}
	if filter.CategoryID > 0 {
		params.Set("category_id", strconv.FormatInt(filter.CategoryID, 10))
	}
	if filter.Status != "" {
		params.Set("status", filter.Status)
	}
	for _, s := range filter.Statuses {
		params.Add("status", s)
	}
	if filter.Starred != nil {
		if *filter.Starred {
			params.Set("starred", "true")
		} else {
			params.Set("starred", "false")
		}
	}
	if filter.Limit > 0 {
		params.Set("limit", strconv.Itoa(filter.Limit))
	}
	if filter.Offset > 0 {
		params.Set("offset", strconv.Itoa(filter.Offset))
	}
	if filter.Direction != "" {
		params.Set("direction", filter.Direction)
	}
	if filter.Order != "" {
		params.Set("order", filter.Order)
	}
	if filter.Search != "" {
		params.Set("search", filter.Search)
	}
	if filter.Before != nil {
		params.Set("before", strconv.FormatInt(*filter.Before, 10))
	}
	if filter.After != nil {
		params.Set("after", strconv.FormatInt(*filter.After, 10))
	}
	if filter.PublishedBefore != nil {
		params.Set("published_before", strconv.FormatInt(*filter.PublishedBefore, 10))
	}
	if filter.PublishedAfter != nil {
		params.Set("published_after", strconv.FormatInt(*filter.PublishedAfter, 10))
	}
	if filter.ChangedBefore != nil {
		params.Set("changed_before", strconv.FormatInt(*filter.ChangedBefore, 10))
	}
	if filter.ChangedAfter != nil {
		params.Set("changed_after", strconv.FormatInt(*filter.ChangedAfter, 10))
	}
	if filter.BeforeEntryID != nil {
		params.Set("before_entry_id", strconv.FormatInt(*filter.BeforeEntryID, 10))
	}
	if filter.AfterEntryID > 0 {
		params.Set("after_entry_id", strconv.FormatInt(filter.AfterEntryID, 10))
	}
	if filter.GloballyVisible != nil {
		if *filter.GloballyVisible {
			params.Set("globally_visible", "true")
		} else {
			params.Set("globally_visible", "false")
		}
	}
	return params.Encode()
}

// ============================================================================
// Authentication & Connection
// ============================================================================

// TestConnection verifies the Miniflux connection by fetching the current user
func (c *Client) TestConnection(ctx context.Context) error {
	req, err := c.newRequest(ctx, http.MethodGet, "/me", nil)
	if err != nil {
		return err
	}

	var user User
	if err := c.do(req, &user); err != nil {
		return fmt.Errorf("connection test failed: %w", err)
	}

	c.userID = user.ID
	Logger.Printf("[Miniflux] Connected as user: %s (ID: %d)", user.Username, user.ID)
	return nil
}

// GetUserID returns the cached user ID (must call TestConnection first)
func (c *Client) GetUserID(ctx context.Context) (int64, error) {
	if c.userID > 0 {
		return c.userID, nil
	}

	req, err := c.newRequest(ctx, http.MethodGet, "/me", nil)
	if err != nil {
		return 0, err
	}

	var user User
	if err := c.do(req, &user); err != nil {
		return 0, fmt.Errorf("get user failed: %w", err)
	}

	c.userID = user.ID
	return user.ID, nil
}

// GetVersion retrieves Miniflux version information
func (c *Client) GetVersion(ctx context.Context) (*VersionInfo, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/version", nil)
	if err != nil {
		return nil, err
	}

	var info VersionInfo
	if err := c.do(req, &info); err != nil {
		return nil, fmt.Errorf("get version failed: %w", err)
	}

	return &info, nil
}

// Healthcheck checks if Miniflux is healthy
func (c *Client) Healthcheck(ctx context.Context) error {
	healthURL := strings.TrimRight(c.baseURL, "/v1") + "/healthcheck"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
	if err != nil {
		return err
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("healthcheck failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("healthcheck failed with status %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// ============================================================================
// Feed Operations
// ============================================================================

// GetFeeds retrieves all feeds from Miniflux
func (c *Client) GetFeeds(ctx context.Context) ([]Feed, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/feeds", nil)
	if err != nil {
		return nil, err
	}

	var feeds []Feed
	if err := c.do(req, &feeds); err != nil {
		Logger.Printf("[Miniflux Client] GetFeeds failed: %v", err)
		return nil, fmt.Errorf("get feeds failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] GetFeeds: %d feeds", len(feeds))
	return feeds, nil
}

// GetFeed retrieves a single feed by ID
func (c *Client) GetFeed(ctx context.Context, feedID int64) (*Feed, error) {
	req, err := c.newRequest(ctx, http.MethodGet, fmt.Sprintf("/feeds/%d", feedID), nil)
	if err != nil {
		return nil, err
	}

	var feed Feed
	if err := c.do(req, &feed); err != nil {
		return nil, fmt.Errorf("get feed %d failed: %w", feedID, err)
	}

	return &feed, nil
}

// GetCategoryFeeds retrieves feeds for a specific category
func (c *Client) GetCategoryFeeds(ctx context.Context, categoryID int64) ([]Feed, error) {
	req, err := c.newRequest(ctx, http.MethodGet, fmt.Sprintf("/categories/%d/feeds", categoryID), nil)
	if err != nil {
		return nil, err
	}

	var feeds []Feed
	if err := c.do(req, &feeds); err != nil {
		return nil, fmt.Errorf("get category feeds failed: %w", err)
	}

	return feeds, nil
}

// CreateFeed creates a new feed on the Miniflux server
func (c *Client) CreateFeed(ctx context.Context, reqBody FeedCreateRequest) (int64, error) {
	body, err := json.Marshal(reqBody)
	if err != nil {
		return 0, fmt.Errorf("marshal request: %w", err)
	}

	req, err := c.newRequest(ctx, http.MethodPost, "/feeds", bytes.NewReader(body))
	if err != nil {
		return 0, err
	}

	var resp FeedCreateResponse
	if err := c.do(req, &resp); err != nil {
		return 0, fmt.Errorf("create feed failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] CreateFeed: %d", resp.FeedID)
	return resp.FeedID, nil
}

// UpdateFeed updates an existing feed on the Miniflux server
func (c *Client) UpdateFeed(ctx context.Context, feedID int64, reqBody FeedUpdateRequest) (*Feed, error) {
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := c.newRequest(ctx, http.MethodPut, fmt.Sprintf("/feeds/%d", feedID), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	var feed Feed
	if err := c.do(req, &feed); err != nil {
		return nil, fmt.Errorf("update feed failed: %w", err)
	}

	return &feed, nil
}

// RefreshFeed refreshes a specific feed
func (c *Client) RefreshFeed(ctx context.Context, feedID int64) error {
	req, err := c.newRequest(ctx, http.MethodPut, fmt.Sprintf("/feeds/%d/refresh", feedID), nil)
	if err != nil {
		return err
	}

	if err := c.do(req, nil); err != nil {
		return fmt.Errorf("refresh feed failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] RefreshFeed: %d", feedID)
	return nil
}

// RefreshAllFeeds refreshes all feeds
func (c *Client) RefreshAllFeeds(ctx context.Context) error {
	req, err := c.newRequest(ctx, http.MethodPut, "/feeds/refresh", nil)
	if err != nil {
		return err
	}

	if err := c.do(req, nil); err != nil {
		return fmt.Errorf("refresh all feeds failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] RefreshAllFeeds: success")
	return nil
}

// DeleteFeed removes a feed from the Miniflux server
func (c *Client) DeleteFeed(ctx context.Context, feedID int64) error {
	req, err := c.newRequest(ctx, http.MethodDelete, fmt.Sprintf("/feeds/%d", feedID), nil)
	if err != nil {
		return err
	}

	if err := c.do(req, nil); err != nil {
		return fmt.Errorf("delete feed failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] DeleteFeed: %d", feedID)
	return nil
}

// GetFeedIcon retrieves a feed icon by feed ID
func (c *Client) GetFeedIcon(ctx context.Context, feedID int64) (*FeedIcon, error) {
	req, err := c.newRequest(ctx, http.MethodGet, fmt.Sprintf("/feeds/%d/icon", feedID), nil)
	if err != nil {
		return nil, err
	}

	var icon FeedIcon
	if err := c.do(req, &icon); err != nil {
		return nil, fmt.Errorf("get feed icon %d failed: %w", feedID, err)
	}

	return &icon, nil
}

// GetFeedIconByIconID retrieves a feed icon by icon ID
func (c *Client) GetFeedIconByIconID(ctx context.Context, iconID int64) (*FeedIcon, error) {
	req, err := c.newRequest(ctx, http.MethodGet, fmt.Sprintf("/icons/%d", iconID), nil)
	if err != nil {
		return nil, err
	}

	var icon FeedIcon
	if err := c.do(req, &icon); err != nil {
		return nil, fmt.Errorf("get icon %d failed: %w", iconID, err)
	}

	return &icon, nil
}

// MarkFeedAsRead marks all entries in a feed as read
func (c *Client) MarkFeedAsRead(ctx context.Context, feedID int64) error {
	req, err := c.newRequest(ctx, http.MethodPut, fmt.Sprintf("/feeds/%d/mark-all-as-read", feedID), nil)
	if err != nil {
		return err
	}

	if err := c.do(req, nil); err != nil {
		Logger.Printf("[Miniflux Client] MarkFeedAsRead (feed=%d) failed: %v", feedID, err)
		return fmt.Errorf("mark feed as read failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] MarkFeedAsRead (feed=%d)", feedID)
	return nil
}

// ============================================================================
// Category Operations
// ============================================================================

// GetCategories retrieves all categories from Miniflux
func (c *Client) GetCategories(ctx context.Context) ([]Category, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/categories", nil)
	if err != nil {
		return nil, err
	}

	var categories []Category
	if err := c.do(req, &categories); err != nil {
		Logger.Printf("[Miniflux Client] GetCategories failed: %v", err)
		return nil, fmt.Errorf("get categories failed: %w", err)
	}

	return categories, nil
}

// GetCategoriesWithCounts retrieves all categories with unread/feed counts
func (c *Client) GetCategoriesWithCounts(ctx context.Context) ([]Category, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/categories?counts=true", nil)
	if err != nil {
		return nil, err
	}

	var categories []Category
	if err := c.do(req, &categories); err != nil {
		Logger.Printf("[Miniflux Client] GetCategoriesWithCounts failed: %v", err)
		return nil, fmt.Errorf("get categories with counts failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] GetCategoriesWithCounts: %d categories", len(categories))
	return categories, nil
}

// CreateCategory creates a new category on the Miniflux server
func (c *Client) CreateCategory(ctx context.Context, reqBody CategoryRequest) (*Category, error) {
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := c.newRequest(ctx, http.MethodPost, "/categories", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	var category Category
	if err := c.do(req, &category); err != nil {
		return nil, fmt.Errorf("create category failed: %w", err)
	}

	return &category, nil
}

// UpdateCategory updates an existing category on the Miniflux server
func (c *Client) UpdateCategory(ctx context.Context, categoryID int64, reqBody CategoryRequest) (*Category, error) {
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := c.newRequest(ctx, http.MethodPut, fmt.Sprintf("/categories/%d", categoryID), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	var category Category
	if err := c.do(req, &category); err != nil {
		return nil, fmt.Errorf("update category failed: %w", err)
	}

	return &category, nil
}

// RefreshCategory refreshes all feeds in a category
func (c *Client) RefreshCategory(ctx context.Context, categoryID int64) error {
	req, err := c.newRequest(ctx, http.MethodPut, fmt.Sprintf("/categories/%d/refresh", categoryID), nil)
	if err != nil {
		return err
	}

	if err := c.do(req, nil); err != nil {
		return fmt.Errorf("refresh category failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] RefreshCategory: %d", categoryID)
	return nil
}

// DeleteCategory removes a category from the Miniflux server
func (c *Client) DeleteCategory(ctx context.Context, categoryID int64) error {
	req, err := c.newRequest(ctx, http.MethodDelete, fmt.Sprintf("/categories/%d", categoryID), nil)
	if err != nil {
		return err
	}

	if err := c.do(req, nil); err != nil {
		return fmt.Errorf("delete category failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] DeleteCategory: %d", categoryID)
	return nil
}

// MarkCategoryAsRead marks all entries in a category as read
func (c *Client) MarkCategoryAsRead(ctx context.Context, categoryID int64) error {
	req, err := c.newRequest(ctx, http.MethodPut, fmt.Sprintf("/categories/%d/mark-all-as-read", categoryID), nil)
	if err != nil {
		return err
	}

	if err := c.do(req, nil); err != nil {
		Logger.Printf("[Miniflux Client] MarkCategoryAsRead (category=%d) failed: %v", categoryID, err)
		return fmt.Errorf("mark category as read failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] MarkCategoryAsRead (category=%d)", categoryID)
	return nil
}

// MarkAllAsRead marks all entries for the current user as read
func (c *Client) MarkAllAsRead(ctx context.Context) error {
	userID, err := c.GetUserID(ctx)
	if err != nil {
		return fmt.Errorf("get user ID: %w", err)
	}

	req, err := c.newRequest(ctx, http.MethodPut, fmt.Sprintf("/users/%d/mark-all-as-read", userID), nil)
	if err != nil {
		return err
	}

	if err := c.do(req, nil); err != nil {
		Logger.Printf("[Miniflux Client] MarkAllAsRead failed: %v", err)
		return fmt.Errorf("mark all as read failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] MarkAllAsRead: success")
	return nil
}

// FlushHistory flushes the read history
func (c *Client) FlushHistory(ctx context.Context) error {
	req, err := c.newRequest(ctx, http.MethodPut, "/flush-history", nil)
	if err != nil {
		return err
	}

	if err := c.do(req, nil); err != nil {
		return fmt.Errorf("flush history failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] FlushHistory: success")
	return nil
}

// GetCounters retrieves unread/read counts for each feed
func (c *Client) GetCounters(ctx context.Context) (*CountersResponse, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/feeds/counters", nil)
	if err != nil {
		return nil, err
	}

	var counters CountersResponse
	if err := c.do(req, &counters); err != nil {
		Logger.Printf("[Miniflux Client] GetCounters failed: %v", err)
		return nil, fmt.Errorf("get counters failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] GetCounters: unreads=%d, reads=%d", len(counters.Unreads), len(counters.Reads))
	return &counters, nil
}

// ============================================================================
// Entry Operations
// ============================================================================

// GetEntry retrieves a single entry by ID
func (c *Client) GetEntry(ctx context.Context, entryID int64) (*Entry, error) {
	req, err := c.newRequest(ctx, http.MethodGet, fmt.Sprintf("/entries/%d", entryID), nil)
	if err != nil {
		return nil, err
	}

	var entry Entry
	if err := c.do(req, &entry); err != nil {
		return nil, fmt.Errorf("get entry %d failed: %w", entryID, err)
	}

	return &entry, nil
}

// GetFeedEntry retrieves a single entry within a feed context
func (c *Client) GetFeedEntry(ctx context.Context, feedID, entryID int64) (*Entry, error) {
	req, err := c.newRequest(ctx, http.MethodGet, fmt.Sprintf("/feeds/%d/entries/%d", feedID, entryID), nil)
	if err != nil {
		return nil, err
	}

	var entry Entry
	if err := c.do(req, &entry); err != nil {
		return nil, fmt.Errorf("get feed entry %d/%d failed: %w", feedID, entryID, err)
	}

	return &entry, nil
}

// GetEntries retrieves entries with optional filters
func (c *Client) GetEntries(ctx context.Context, filter EntryFilter) (*EntriesResponse, error) {
	path := "/entries"
	if encoded := buildEntryFilterParams(filter); encoded != "" {
		path += "?" + encoded
	}

	req, err := c.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}

	var result EntriesResponse
	if err := c.do(req, &result); err != nil {
		Logger.Printf("[Miniflux Client] GetEntries failed: %v", err)
		return nil, fmt.Errorf("get entries failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] GetEntries: %d entries (total=%d)", len(result.Entries), result.Total)
	return &result, nil
}

// GetFeedEntries retrieves entries for a specific feed
func (c *Client) GetFeedEntries(ctx context.Context, feedID int64, filter EntryFilter) (*EntriesResponse, error) {
	filter.FeedID = feedID
	path := fmt.Sprintf("/feeds/%d/entries", feedID)
	if encoded := buildEntryFilterParams(filter); encoded != "" {
		path += "?" + encoded
	}

	req, err := c.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}

	var result EntriesResponse
	if err := c.do(req, &result); err != nil {
		Logger.Printf("[Miniflux Client] GetFeedEntries (feed=%d) failed: %v", feedID, err)
		return nil, fmt.Errorf("get feed entries failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] GetFeedEntries (feed=%d): %d entries (total=%d)", feedID, len(result.Entries), result.Total)
	return &result, nil
}

// GetCategoryEntries retrieves entries for a specific category
func (c *Client) GetCategoryEntries(ctx context.Context, categoryID int64, filter EntryFilter) (*EntriesResponse, error) {
	filter.CategoryID = categoryID
	path := fmt.Sprintf("/categories/%d/entries", categoryID)
	if encoded := buildEntryFilterParams(filter); encoded != "" {
		path += "?" + encoded
	}

	req, err := c.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}

	var result EntriesResponse
	if err := c.do(req, &result); err != nil {
		Logger.Printf("[Miniflux Client] GetCategoryEntries (category=%d) failed: %v", categoryID, err)
		return nil, fmt.Errorf("get category entries failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] GetCategoryEntries (category=%d): %d entries (total=%d)", categoryID, len(result.Entries), result.Total)
	return &result, nil
}

// GetEntryIDs retrieves entry IDs matching filter criteria
func (c *Client) GetEntryIDs(ctx context.Context, filter EntryFilter) (*EntryIDsResponse, error) {
	path := "/entries/ids"
	if encoded := buildEntryFilterParams(filter); encoded != "" {
		path += "?" + encoded
	}

	req, err := c.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}

	var result EntryIDsResponse
	if err := c.do(req, &result); err != nil {
		Logger.Printf("[Miniflux Client] GetEntryIDs failed: %v", err)
		return nil, fmt.Errorf("get entry IDs failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] GetEntryIDs: %d ids (total=%d)", len(result.EntryIDs), result.Total)
	return &result, nil
}

// UpdateEntries updates entries (mark as read/unread, star/unstar)
func (c *Client) UpdateEntries(ctx context.Context, entryIDs []int64, status string, starred *bool) error {
	if len(entryIDs) == 0 {
		return nil
	}

	reqBody := EntryUpdateRequest{
		EntryIDs: entryIDs,
		Status:   status,
		Starred:  starred,
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return fmt.Errorf("marshal request failed: %w", err)
	}

	req, err := c.newRequest(ctx, http.MethodPut, "/entries", bytes.NewReader(body))
	if err != nil {
		return err
	}

	if err := c.do(req, nil); err != nil {
		Logger.Printf("[Miniflux Client] UpdateEntries failed (%d entries, status=%s): %v", len(entryIDs), status, err)
		return fmt.Errorf("update entries failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] UpdateEntries: %d entries -> status=%s", len(entryIDs), status)
	return nil
}

// UpdateEntry updates a single entry's title or content
func (c *Client) UpdateEntry(ctx context.Context, entryID int64, reqBody EntryUpdateSingleRequest) (*Entry, error) {
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := c.newRequest(ctx, http.MethodPut, fmt.Sprintf("/entries/%d", entryID), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	var entry Entry
	if err := c.do(req, &entry); err != nil {
		return nil, fmt.Errorf("update entry failed: %w", err)
	}

	return &entry, nil
}

// ToggleBookmark toggles the bookmark status of an entry
func (c *Client) ToggleBookmark(ctx context.Context, entryID int64) error {
	req, err := c.newRequest(ctx, http.MethodPut, fmt.Sprintf("/entries/%d/bookmark", entryID), nil)
	if err != nil {
		return err
	}

	if err := c.do(req, nil); err != nil {
		return fmt.Errorf("toggle bookmark failed: %w", err)
	}

	return nil
}

// ImportEntry imports an entry into a feed
func (c *Client) ImportEntry(ctx context.Context, feedID int64, reqBody ImportEntryRequest) (int64, error) {
	body, err := json.Marshal(reqBody)
	if err != nil {
		return 0, fmt.Errorf("marshal request: %w", err)
	}

	req, err := c.newRequest(ctx, http.MethodPost, fmt.Sprintf("/feeds/%d/entries/import", feedID), bytes.NewReader(body))
	if err != nil {
		return 0, err
	}

	var resp ImportEntryResponse
	if err := c.do(req, &resp); err != nil {
		return 0, fmt.Errorf("import entry failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] ImportEntry: %d -> feed %d", resp.ID, feedID)
	return resp.ID, nil
}

// SaveEntry saves an entry to third-party services
func (c *Client) SaveEntry(ctx context.Context, entryID int64) error {
	req, err := c.newRequest(ctx, http.MethodPost, fmt.Sprintf("/entries/%d/save", entryID), nil)
	if err != nil {
		return err
	}

	if err := c.do(req, nil); err != nil {
		return fmt.Errorf("save entry failed: %w", err)
	}

	return nil
}

// FetchContent fetches the original article content
func (c *Client) FetchContent(ctx context.Context, entryID int64, updateContent bool) (*FetchContentResponse, error) {
	path := fmt.Sprintf("/entries/%d/fetch-content", entryID)
	if updateContent {
		path += "?update_content=true"
	}

	req, err := c.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}

	var resp FetchContentResponse
	if err := c.do(req, &resp); err != nil {
		return nil, fmt.Errorf("fetch content failed: %w", err)
	}

	return &resp, nil
}

// ============================================================================
// User Operations
// ============================================================================

// GetUsers retrieves all users (admin only)
func (c *Client) GetUsers(ctx context.Context) ([]User, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/users", nil)
	if err != nil {
		return nil, err
	}

	var users []User
	if err := c.do(req, &users); err != nil {
		return nil, fmt.Errorf("get users failed: %w", err)
	}

	return users, nil
}

// GetUser retrieves a user by ID or username
func (c *Client) GetUser(ctx context.Context, identifier string) (*User, error) {
	req, err := c.newRequest(ctx, http.MethodGet, fmt.Sprintf("/users/%s", identifier), nil)
	if err != nil {
		return nil, err
	}

	var user User
	if err := c.do(req, &user); err != nil {
		return nil, fmt.Errorf("get user failed: %w", err)
	}

	return &user, nil
}

// CreateUser creates a new user (admin only)
func (c *Client) CreateUser(ctx context.Context, reqBody UserCreateRequest) (*User, error) {
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := c.newRequest(ctx, http.MethodPost, "/users", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	var user User
	if err := c.do(req, &user); err != nil {
		return nil, fmt.Errorf("create user failed: %w", err)
	}

	return &user, nil
}

// UpdateUser updates an existing user (admin only)
func (c *Client) UpdateUser(ctx context.Context, userID int64, reqBody UserUpdateRequest) (*User, error) {
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := c.newRequest(ctx, http.MethodPut, fmt.Sprintf("/users/%d", userID), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	var user User
	if err := c.do(req, &user); err != nil {
		return nil, fmt.Errorf("update user failed: %w", err)
	}

	return &user, nil
}

// DeleteUser removes a user (admin only)
func (c *Client) DeleteUser(ctx context.Context, userID int64) error {
	req, err := c.newRequest(ctx, http.MethodDelete, fmt.Sprintf("/users/%d", userID), nil)
	if err != nil {
		return err
	}

	if err := c.do(req, nil); err != nil {
		return fmt.Errorf("delete user failed: %w", err)
	}

	return nil
}

// MarkUserAsRead marks all entries for a specific user as read (admin only)
func (c *Client) MarkUserAsRead(ctx context.Context, userID int64) error {
	req, err := c.newRequest(ctx, http.MethodPut, fmt.Sprintf("/users/%d/mark-all-as-read", userID), nil)
	if err != nil {
		return err
	}

	if err := c.do(req, nil); err != nil {
		return fmt.Errorf("mark user as read failed: %w", err)
	}

	return nil
}

// ============================================================================
// API Key Operations
// ============================================================================

// GetAPIKeys retrieves all API keys for the current user
func (c *Client) GetAPIKeys(ctx context.Context) ([]APIKey, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/api-keys", nil)
	if err != nil {
		return nil, err
	}

	var keys []APIKey
	if err := c.do(req, &keys); err != nil {
		return nil, fmt.Errorf("get API keys failed: %w", err)
	}

	return keys, nil
}

// CreateAPIKey creates a new API key
func (c *Client) CreateAPIKey(ctx context.Context, description string) (*APIKey, error) {
	reqBody := APIKeyCreateRequest{Description: description}
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := c.newRequest(ctx, http.MethodPost, "/api-keys", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	var key APIKey
	if err := c.do(req, &key); err != nil {
		return nil, fmt.Errorf("create API key failed: %w", err)
	}

	return &key, nil
}

// DeleteAPIKey removes an API key
func (c *Client) DeleteAPIKey(ctx context.Context, keyID int64) error {
	req, err := c.newRequest(ctx, http.MethodDelete, fmt.Sprintf("/api-keys/%d", keyID), nil)
	if err != nil {
		return err
	}

	if err := c.do(req, nil); err != nil {
		return fmt.Errorf("delete API key failed: %w", err)
	}

	return nil
}

// ============================================================================
// Discovery & OPML
// ============================================================================

// Discover discovers RSS/Atom subscriptions from a URL
func (c *Client) Discover(ctx context.Context, reqBody DiscoverRequest) ([]DiscoverResult, error) {
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := c.newRequest(ctx, http.MethodPost, "/discover", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	var results []DiscoverResult
	if err := c.do(req, &results); err != nil {
		return nil, fmt.Errorf("discover failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] Discover: %d results for %s", len(results), reqBody.URL)
	return results, nil
}

// OPMLExport exports all feeds as OPML XML
func (c *Client) OPMLExport(ctx context.Context) ([]byte, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/export", nil)
	if err != nil {
		return nil, err
	}

	return c.doRaw(req)
}

// OPMLImport imports feeds from an OPML XML document
func (c *Client) OPMLImport(ctx context.Context, opmlData []byte) error {
	req, err := c.newRequest(ctx, http.MethodPost, "/import", bytes.NewReader(opmlData))
	if err != nil {
		return err
	}

	var resp OPMLImportResponse
	if err := c.do(req, &resp); err != nil {
		return fmt.Errorf("OPML import failed: %w", err)
	}

	Logger.Printf("[Miniflux Client] OPMLImport: %s", resp.Message)
	return nil
}
