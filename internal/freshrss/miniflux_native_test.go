package freshrss

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"MrRSS/internal/database"
	miniflux "MrRSS/internal/miniflux"
	"MrRSS/internal/models"
)

type fakeMinifluxServer struct {
	t          *testing.T
	server     *httptest.Server
	mu         sync.Mutex
	feeds      []miniflux.Feed
	entries    map[int64]*miniflux.Entry
	requests   []string
	toggles    int
	failToggle bool
	meStatus   int
}

func newFakeMinifluxServer(t *testing.T, feeds []miniflux.Feed, entries []*miniflux.Entry) *fakeMinifluxServer {
	t.Helper()
	fake := &fakeMinifluxServer{t: t, feeds: feeds, entries: make(map[int64]*miniflux.Entry)}
	for _, entry := range entries {
		entryCopy := *entry
		fake.entries[entry.ID] = &entryCopy
	}
	fake.server = httptest.NewServer(http.HandlerFunc(fake.handle))
	t.Cleanup(fake.server.Close)
	return fake
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func (f *fakeMinifluxServer) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.RequestURI())
	if r.Header.Get("X-Auth-Token") != "test-key" {
		w.WriteHeader(http.StatusUnauthorized)
		writeJSON(w, map[string]string{"error_message": "unauthorized"})
		return
	}

	path := r.URL.Path
	switch {
	case r.Method == http.MethodGet && path == "/v1/me":
		if f.meStatus != 0 {
			w.WriteHeader(f.meStatus)
			writeJSON(w, map[string]string{"error_message": "authentication failed"})
			return
		}
		writeJSON(w, miniflux.User{ID: 1, Username: "reader"})
	case r.Method == http.MethodGet && path == "/v1/feeds":
		writeJSON(w, f.feeds)
	case r.Method == http.MethodGet && path == "/v1/entries":
		f.handleEntries(w, r.URL.Query())
	case r.Method == http.MethodPut && path == "/v1/entries":
		var payload struct {
			EntryIDs []int64 `json:"entry_ids"`
			Status   string  `json:"status"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for _, id := range payload.EntryIDs {
			if entry := f.entries[id]; entry != nil {
				entry.Status = payload.Status
			}
		}
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPut && strings.HasPrefix(path, "/v1/entries/") && strings.HasSuffix(path, "/bookmark"):
		id, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(path, "/v1/entries/"), "/bookmark"), 10, 64)
		if err != nil || f.entries[id] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.failToggle {
			w.WriteHeader(http.StatusInternalServerError)
			writeJSON(w, map[string]string{"error_message": "toggle failed"})
			return
		}
		f.entries[id].Starred = !f.entries[id].Starred
		f.toggles++
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/v1/entries/"):
		id, err := strconv.ParseInt(strings.TrimPrefix(path, "/v1/entries/"), 10, 64)
		if err != nil || f.entries[id] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, f.entries[id])
	default:
		f.t.Errorf("unexpected Miniflux request %s %s", r.Method, r.URL.RequestURI())
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeMinifluxServer) handleEntries(w http.ResponseWriter, query url.Values) {
	var matched []miniflux.Entry
	for _, entry := range f.entries {
		if raw := query.Get("feed_id"); raw != "" {
			feedID, _ := strconv.ParseInt(raw, 10, 64)
			if entry.FeedID != feedID {
				continue
			}
		}
		if query.Get("starred") == "true" && !entry.Starred {
			continue
		}
		if statuses := query["status"]; len(statuses) > 0 {
			ok := false
			for _, status := range statuses {
				if entry.Status == status {
					ok = true
					break
				}
			}
			if !ok {
				continue
			}
		}
		matched = append(matched, *entry)
	}
	sort.Slice(matched, func(i, j int) bool { return matched[i].ID > matched[j].ID })
	total := len(matched)
	offset, _ := strconv.Atoi(query.Get("offset"))
	limit, _ := strconv.Atoi(query.Get("limit"))
	if limit <= 0 {
		limit = 100
	}
	if offset > len(matched) {
		offset = len(matched)
	}
	end := offset + limit
	if end > len(matched) {
		end = len(matched)
	}
	writeJSON(w, miniflux.EntriesResponse{Total: total, Entries: matched[offset:end]})
}

func (f *fakeMinifluxServer) sawPathPrefix(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, request := range f.requests {
		if strings.Contains(request, " "+prefix) {
			return true
		}
	}
	return false
}

func newNativeSyncTestDB(t *testing.T) *database.DB {
	t.Helper()
	db, err := database.NewDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func nativeTestConfig(serverURL string) database.ReaderConfig {
	return database.ReaderConfig{Provider: "miniflux", ServerURL: serverURL, APIKey: "test-key"}
}

func testEntry(id, feedID int64, title, entryURL, status string, starred bool) *miniflux.Entry {
	return &miniflux.Entry{
		ID:          id,
		FeedID:      feedID,
		Title:       title,
		URL:         entryURL,
		Content:     "<p>body " + strconv.FormatInt(id, 10) + "</p>",
		Author:      "Author",
		PublishedAt: time.Date(2026, 9, 12, 1, 2, 3, 0, time.UTC),
		CreatedAt:   time.Date(2026, 9, 12, 1, 2, 3, 0, time.UTC),
		Status:      status,
		Starred:     starred,
	}
}

func TestNativeMinifluxSyncPullsAndDeduplicates(t *testing.T) {
	db := newNativeSyncTestDB(t)
	fake := newFakeMinifluxServer(t,
		[]miniflux.Feed{{
			ID:       42,
			Title:    "Remote Feed",
			FeedURL:  "https://example.test/rss",
			SiteURL:  "https://example.test",
			Category: &miniflux.Category{ID: 7, Title: "News"},
		}},
		[]*miniflux.Entry{
			testEntry(101, 42, "Read story", "https://example.test/101", "read", true),
			testEntry(102, 42, "Unread story", "https://example.test/102", "unread", false),
		},
	)
	service, err := NewReaderSyncService(nativeTestConfig(fake.server.URL), db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := service.Sync(ctx)
	if err != nil || !result.PullSuccess || !result.PushSuccess {
		t.Fatalf("Sync() = %+v, %v", result, err)
	}
	if fake.sawPathPrefix("/reader/") || fake.sawPathPrefix("/accounts/") {
		t.Fatal("native Miniflux sync used Google Reader endpoints")
	}

	feeds, err := db.GetFeeds()
	if err != nil || len(feeds) != 1 {
		t.Fatalf("feeds = %+v, %v", feeds, err)
	}
	feed := feeds[0]
	if feed.SyncProvider != "miniflux" || !feed.IsFreshRSSSource || feed.FreshRSSStreamID != "42" || feed.Title != "Remote Feed" || feed.Category != "News" {
		t.Fatalf("unexpected synced feed: %+v", feed)
	}
	articles, err := db.GetArticles("all", feed.ID, "", false, 100, 0)
	if err != nil || len(articles) != 2 {
		t.Fatalf("articles = %+v, %v", articles, err)
	}
	byURL := map[string]models.Article{}
	for _, article := range articles {
		byURL[article.URL] = article
	}
	read := byURL["https://example.test/101"]
	if read.FreshRSSItemID != "101" || !read.IsRead || !read.IsFavorite {
		t.Fatalf("unexpected read article: %+v", read)
	}
	content, found, err := db.GetArticleContent(read.ID)
	if err != nil || !found || content != "<p>body 101</p>" {
		t.Fatalf("content = %q, %v, %v", content, found, err)
	}
	unread := byURL["https://example.test/102"]
	if unread.FreshRSSItemID != "102" || unread.IsRead || unread.IsFavorite {
		t.Fatalf("unexpected unread article: %+v", unread)
	}

	if _, err := service.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	feeds, _ = db.GetFeeds()
	articles, _ = db.GetArticles("all", feed.ID, "", false, 100, 0)
	if len(feeds) != 1 || len(articles) != 2 {
		t.Fatalf("second sync duplicated data: feeds=%d articles=%d", len(feeds), len(articles))
	}
}

func TestNativeMinifluxCategoryConflictIsStable(t *testing.T) {
	db := newNativeSyncTestDB(t)
	if _, err := db.AddFeed(&models.Feed{Title: "Local", URL: "https://local.test/rss", Category: "News"}); err != nil {
		t.Fatal(err)
	}
	fake := newFakeMinifluxServer(t,
		[]miniflux.Feed{{
			ID:       42,
			Title:    "Remote",
			FeedURL:  "https://remote.test/rss",
			Category: &miniflux.Category{ID: 7, Title: "News"},
		}},
		nil,
	)
	service, err := NewReaderSyncService(nativeTestConfig(fake.server.URL), db)
	if err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 2; pass++ {
		if _, err := service.Sync(context.Background()); err != nil {
			t.Fatalf("sync pass %d: %v", pass, err)
		}
		feeds, err := db.GetFeeds()
		if err != nil {
			t.Fatal(err)
		}
		for _, feed := range feeds {
			if feed.SyncProvider == "miniflux" && feed.Category != "News (Miniflux)" {
				t.Fatalf("pass %d unstable Miniflux category: %q", pass, feed.Category)
			}
		}
	}
}

func TestNativeMinifluxGetStreamContentsPaginationAndMapping(t *testing.T) {
	emptyURL := testEntry(103, 42, "No URL", "", "unread", false)
	fake := newFakeMinifluxServer(t, nil, []*miniflux.Entry{
		testEntry(101, 42, "First", "https://example.test/101", "read", true),
		testEntry(102, 42, "Second", "https://example.test/102", "unread", false),
		emptyURL,
	})
	client, err := miniflux.NewClient(fake.server.URL, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	adapter := &nativeMinifluxClient{client: client}
	ctx := context.Background()
	first, err := adapter.GetStreamContents(ctx, "42", nil, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Items) != 2 || first.Continuation != "2" || first.pageSize != 2 {
		t.Fatalf("unexpected first page: %+v", first)
	}
	if first.Items[0].ID != "103" || first.Items[0].URL != "miniflux://entry/103" || first.Items[1].ID != "102" || first.Items[1].OriginStreamID != "42" || first.Items[1].URL != "https://example.test/102" {
		t.Fatalf("unexpected mapped items: %+v", first.Items)
	}
	second, err := adapter.GetStreamContents(ctx, "42", nil, 2, first.Continuation)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Items) != 1 || second.Items[0].ID != "101" || second.Continuation != "" {
		t.Fatalf("unexpected second page: %+v", second)
	}
	if len(second.Items[0].Categories) != 2 || second.Items[0].Categories[0] != TagRead || second.Items[0].Categories[1] != TagStarred {
		t.Fatalf("unexpected state mapping: %+v", second.Items[0].Categories)
	}
	fake.mu.Lock()
	requests := append([]string(nil), fake.requests...)
	fake.mu.Unlock()
	if len(requests) < 2 || !strings.Contains(requests[0], "feed_id=42") || !strings.Contains(requests[0], "status=read") || !strings.Contains(requests[0], "status=unread") || !strings.Contains(requests[0], "limit=2") {
		t.Fatalf("unexpected feed stream query: %v", requests)
	}

	read, err := adapter.GetStreamContents(ctx, TagRead, nil, 10, "")
	if err != nil || len(read.Items) != 1 || read.Items[0].ID != "101" {
		t.Fatalf("read stream = %+v, %v", read, err)
	}
	starred, err := adapter.GetStreamContents(ctx, TagStarred, nil, 10, "")
	if err != nil || len(starred.Items) != 1 || starred.Items[0].ID != "101" {
		t.Fatalf("starred stream = %+v, %v", starred, err)
	}
}

func TestNativeMinifluxStatusSyncIsIdempotent(t *testing.T) {
	db := newNativeSyncTestDB(t)
	feedID, err := db.AddFeed(&models.Feed{Title: "Remote", URL: "https://example.test/rss", IsFreshRSSSource: true, SyncProvider: "miniflux", FreshRSSStreamID: "42"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveArticles(context.Background(), []*models.Article{{FeedID: feedID, Title: "Story", URL: "https://example.test/101", PublishedAt: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	article, err := db.GetArticleByURL("https://example.test/101", "miniflux")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateFreshRSSItemID(article.ID, "101"); err != nil {
		t.Fatal(err)
	}
	fake := newFakeMinifluxServer(t, nil, []*miniflux.Entry{testEntry(101, 42, "Story", "https://example.test/101", "unread", false)})
	service, err := NewReaderSyncService(nativeTestConfig(fake.server.URL), db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := service.SyncArticleStatus(ctx, article.ID, article.URL, database.SyncActionStar); err != nil {
		t.Fatal(err)
	}
	if fake.toggles != 1 || !fake.entries[101].Starred {
		t.Fatalf("star push failed: toggles=%d starred=%v", fake.toggles, fake.entries[101].Starred)
	}
	if err := service.SyncArticleStatus(ctx, article.ID, article.URL, database.SyncActionStar); err != nil {
		t.Fatal(err)
	}
	if fake.toggles != 1 {
		t.Fatalf("repeated star push toggled again: %d", fake.toggles)
	}
	if err := service.SyncArticleStatus(ctx, article.ID, article.URL, database.SyncActionMarkRead); err != nil {
		t.Fatal(err)
	}
	if fake.entries[101].Status != "read" {
		t.Fatalf("read push failed: %q", fake.entries[101].Status)
	}
	if err := service.SyncArticleStatus(ctx, article.ID, article.URL, database.SyncActionMarkUnread); err != nil {
		t.Fatal(err)
	}
	if fake.entries[101].Status != "unread" {
		t.Fatalf("unread push failed: %q", fake.entries[101].Status)
	}
	if err := service.SyncArticleStatus(ctx, article.ID, article.URL, database.SyncActionUnstar); err != nil {
		t.Fatal(err)
	}
	if err := service.SyncArticleStatus(ctx, article.ID, article.URL, database.SyncActionUnstar); err != nil {
		t.Fatal(err)
	}
	if fake.toggles != 2 || fake.entries[101].Starred {
		t.Fatalf("unstar push not idempotent: toggles=%d starred=%v", fake.toggles, fake.entries[101].Starred)
	}
	if pending, err := db.GetPendingSyncCount("miniflux"); err != nil || pending != 0 {
		t.Fatalf("successful immediate syncs queued changes: pending=%d err=%v", pending, err)
	}
}

func TestImmediateStatusSyncQueuesFailuresForRetry(t *testing.T) {
	for _, tc := range []struct {
		name       string
		meStatus   int
		failToggle bool
	}{
		{name: "login failure", meStatus: http.StatusUnauthorized},
		{name: "push failure", failToggle: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newNativeSyncTestDB(t)
			feedID, err := db.AddFeed(&models.Feed{Title: "Remote", URL: "https://example.test/rss", IsFreshRSSSource: true, SyncProvider: "miniflux", FreshRSSStreamID: "42"})
			if err != nil {
				t.Fatal(err)
			}
			if err := db.SaveArticles(context.Background(), []*models.Article{{FeedID: feedID, Title: "Story", URL: "https://example.test/101", PublishedAt: time.Now()}}); err != nil {
				t.Fatal(err)
			}
			article, err := db.GetArticleByURL("https://example.test/101", "miniflux")
			if err != nil {
				t.Fatal(err)
			}
			if err := db.UpdateFreshRSSItemID(article.ID, "101"); err != nil {
				t.Fatal(err)
			}

			fake := newFakeMinifluxServer(t, nil, []*miniflux.Entry{testEntry(101, feedID, "Story", article.URL, "unread", false)})
			fake.meStatus = tc.meStatus
			fake.failToggle = tc.failToggle
			service, err := NewReaderSyncService(nativeTestConfig(fake.server.URL), db)
			if err != nil {
				t.Fatal(err)
			}
			if err := service.SyncArticleStatus(context.Background(), article.ID, article.URL, database.SyncActionStar); err == nil {
				t.Fatal("expected immediate sync failure")
			}
			pending, err := db.GetPendingSyncChanges(10, "miniflux")
			if err != nil || len(pending) != 1 || pending[0].Action != database.SyncActionStar {
				t.Fatalf("retry queue = %+v, %v; want one star action", pending, err)
			}
		})
	}
}

func TestNativeMinifluxQueuedFavoriteRetriesWithoutDoubleToggle(t *testing.T) {
	db := newNativeSyncTestDB(t)
	feedID, err := db.AddFeed(&models.Feed{Title: "Remote", URL: "https://example.test/rss", IsFreshRSSSource: true, SyncProvider: "miniflux", FreshRSSStreamID: "42"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveArticles(context.Background(), []*models.Article{{FeedID: feedID, Title: "Story", URL: "https://example.test/101", PublishedAt: time.Now(), IsFavorite: true}}); err != nil {
		t.Fatal(err)
	}
	article, err := db.GetArticleByURL("https://example.test/101", "miniflux")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateFreshRSSItemID(article.ID, "101"); err != nil {
		t.Fatal(err)
	}
	if err := db.EnqueueSyncChange(article.ID, article.URL, database.SyncActionStar); err != nil {
		t.Fatal(err)
	}
	fake := newFakeMinifluxServer(t, nil, []*miniflux.Entry{testEntry(101, 42, "Story", "https://example.test/101", "unread", false)})
	fake.failToggle = true
	service, err := NewReaderSyncService(nativeTestConfig(fake.server.URL), db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := service.Sync(ctx); err == nil {
		t.Fatal("expected push failure")
	}
	if pending, err := db.GetPendingSyncCount("miniflux"); err != nil || pending != 1 {
		t.Fatalf("pending after failed push = %d, %v", pending, err)
	}
	if saved, _ := db.GetArticleByID(article.ID); !saved.IsFavorite {
		t.Fatal("pending local favorite edit was lost")
	}
	fake.mu.Lock()
	fake.failToggle = false
	fake.mu.Unlock()
	if _, err := service.Sync(ctx); err != nil {
		t.Fatalf("retry sync: %v", err)
	}
	if pending, err := db.GetPendingSyncCount("miniflux"); err != nil || pending != 0 {
		t.Fatalf("pending after retry = %d, %v", pending, err)
	}
	if fake.toggles != 1 || !fake.entries[101].Starred {
		t.Fatalf("favorite retry toggled wrong number of times: %d", fake.toggles)
	}
	if _, err := service.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if fake.toggles != 1 {
		t.Fatalf("settled favorite toggled again: %d", fake.toggles)
	}
}

func TestNativeMinifluxStartSyncClassifiesLoginFailure(t *testing.T) {
	db := newNativeSyncTestDB(t)
	fake := newFakeMinifluxServer(t, nil, nil)
	fake.meStatus = http.StatusUnauthorized
	if err := db.SetSetting("miniflux_enabled", "true"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSetting("miniflux_server_url", fake.server.URL); err != nil {
		t.Fatal(err)
	}
	if err := db.SetEncryptedSetting("miniflux_api_key", "test-key"); err != nil {
		t.Fatal(err)
	}
	const lastGood = "2026-09-12T02:00:00Z"
	if err := db.SetSetting("miniflux_last_sync_time", lastGood); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := StartSync(ctx, db, "miniflux", ""); err != nil {
		t.Fatal(err)
	}
	for IsSyncRunning(db, "miniflux") && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	if ctx.Err() != nil {
		t.Fatal(ctx.Err())
	}
	failure, _ := db.GetSetting("miniflux_last_sync_error")
	success, _ := db.GetSetting("miniflux_last_sync_time")
	attempt, _ := db.GetSetting("miniflux_last_sync_attempt")
	if failure != "login" || success != lastGood || attempt == "" {
		t.Fatalf("sync outcome: failure=%q success=%q attempt=%q", failure, success, attempt)
	}
}
