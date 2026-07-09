# Sync Flows

With the proxy-based architecture, there are no bulk sync operations for article data.
The system has three simple flows: feed list sync, proxy browsing, and status push.

## 1. Feed List Sync

**Trigger:** Application startup, configurable interval (default 30 min), or manual "Sync Now" click.

**Scope:** Feed metadata only. No articles.

```
POST /api/miniflux/sync
  │
  ▼ (async goroutine, 30s timeout)
feed_sync.SyncFeeds(ctx)
  │
  ├── TestConnection() ─── failure ──► log error, abort
  │
  ├── GET /v1/feeds ────── failure ──► log error, abort
  │
  └── For each feed in response:
        │
        ├── EXISTS by feed_url in local feeds table?
        │   ├── YES → UPDATE title, site_url, category
        │   └── NO  → INSERT (is_miniflux_source=1, miniflux_feed_id=N)
        │
        └── (after loop) CLEANUP orphaned Miniflux feeds
              └── DELETE where is_miniflux_source=1
                    AND miniflux_feed_id NOT IN (new IDs)
                    AND no local articles reference it
```

**Result:**
- Sidebar shows Miniflux feeds alongside local feeds
- Each Miniflux feed has `is_miniflux_source=true` flag
- Clicking a Miniflux feed triggers proxy browsing (not local DB query)

## 2. Proxy Browsing

**Trigger:** User clicks a Miniflux feed in sidebar, or navigates to a Miniflux category.

**Scope:** Single page of articles from one feed/category.

```
User clicks Miniflux feed "Tech Blog" in sidebar
  │
  ▼
app.ts setFeed(feedId)
  ├── Reset filter to 'all' (Miniflux feeds don't support all local filter states)
  ├── Set currentFeedId = feedId
  └── fetchArticles()
        │
        ▼
  app.ts fetchArticles()
    ├── Detect is_miniflux_source from feed object
    ├── Build query: {feed_id: N, limit: 50, offset: 0, status?: "unread", starred?: true}
    │
    ├── GET /api/miniflux/articles?feed_id=N&limit=50     [proxy]
    │     └── Handler:
    │           ├── Create miniflux.Client from settings
    │           ├── client.GetEntries(ctx, EntryFilter{...})
    │           │     └── GET /v1/entries?feed_id=N&limit=50  [to Miniflux]
    │           └── Return entries JSON to frontend
    │
    └── Convert MinifluxEntry[] → Article[] (in memory via convertMinifluxEntryToArticle)
          └── Display in ArticleList with standard Article component

── Infinite scroll ──►
    fetchArticles(append=true)
      └── Same flow with offset += 50
```

**Key design decisions:**
- Miniflux handles filtering (unread, starred, search) — not local
- No local article cache — every page load queries Miniflux
- Miniflux entry IDs are converted to negative local IDs for display (`id = -entry.id`)
- Article `feed_id` uses the mapped local feed ID when available; negative `feed_id = -remote_feed_id` is only a fallback for unmapped remote feeds

**Current implementation notes:**
- Frontend maps local `feeds.id` to remote `feeds.miniflux_feed_id` before calling `/api/miniflux/articles`.
- If no explicit status filter is supplied, the backend requests both `read` and `unread` entries so Miniflux `removed` entries do not appear in normal lists.
- Read/favorite changes are routed from `app.ts` through `minifluxStore.updateStatus()` when the article has a negative Miniflux entry ID, a negative fallback feed ID, or a mapped local Miniflux feed.
- Failed Miniflux read/favorite updates roll back the optimistic frontend state when the request returns false.

## 3. Status Push

**Trigger:** User toggles read/unread or star/unstar on an article belonging to a Miniflux feed.

**Scope:** Single article (or batch of articles).

```
User clicks "Mark as Read" on a Miniflux article
  │
  ▼
useArticleActions.ts
  ├── Check is_miniflux_source from article.feed_id
  │     (negative feed_id = Miniflux)
  │
  ├── Get miniflux_entry_id from article.id (negated back: -article.id)
  │
  ├── Update local UI optimistically
  │     └── article.is_read = true (immediate feedback)
  │
  └── POST /api/miniflux/articles/status         [direct push, no DB]
        Body: {entry_ids: [miniflux_entry_id], status: "read"}
        │
        ▼
      HandleUpdateStatus handler
        ├── Create miniflux.Client from settings
        ├── client.UpdateEntries(ctx, [entry_id], "read", nil)
        │     └── PUT /v1/entries  [to Miniflux]
        │           Body: {entry_ids: [123], status: "read"}
        │
        └── Return 200 OK
              └── (on failure, local UI already updated; next refresh syncs)
```

**Star toggle follows same pattern:**
```
POST /api/miniflux/articles/status
  Body: {entry_ids: [123], starred: true}     // star
  Body: {entry_ids: [123], starred: false}    // unstar
```

**Batch operations also supported:**
```
Mark feed as read:
  POST /api/miniflux/feeds/mark-read?id=5
    └── PUT /v1/feeds/5/mark-all-as-read

Mark category as read:
  POST /api/miniflux/categories/mark-read?id=2
    └── PUT /v1/categories/2/mark-all-as-read

Mark all as read:
  POST /api/miniflux/mark-all-read
    └── PUT /v1/users/{userID}/mark-all-as-read
```

## Error Scenarios

### Scenario A: Miniflux Server Unreachable

```
User clicks Miniflux feed
  → GET /api/miniflux/articles fails (connection refused)
  → Handler returns HTTP 500
  → Frontend catches error in fetchArticles()
  → Toast notification: "Failed to load articles"
  → Previous articles (if any) remain visible
  → User can retry manually
```

### Scenario B: Authentication Failure

```
User enters wrong API key
  → Any handler checks miniflux_enabled (true)
  → Creates client with bad key
  → Miniflux returns 403 Forbidden
  → Handler returns HTTP 500 with error message
  → Frontend shows error toast
  → User updates API key in settings → retries
```

### Scenario C: Status Push Fails

```
User marks article as read
  → UI optimistically shows as read (immediate feedback)
  → POST /api/miniflux/articles/status fails (network timeout)
  → Frontend logs error, shows warning toast
  → Next full page refresh re-fetches from Miniflux
  → If Miniflux also failed to persist, article shows as unread again
  → User can retry the action
```

### Scenario D: Feed List Sync Fails

```
Auto-sync interval fires
  → GET /v1/feeds fails
  → Error logged, feed list not updated
  → Sidebar shows previous feed list (stale but functional)
  → Next interval retries automatically
  → Manual "Sync Now" also available
```

## Comparison: Old Architecture vs New

| Aspect | Old (Sync & Store) | New (Proxy) |
|--------|-------------------|-------------|
| Article storage | Local SQLite | Miniflux server only |
| Feed sync scope | Feeds + articles + status | Feeds metadata only |
| Browsing path | Local DB query | Live proxy to Miniflux |
| Status sync path | DB → queue → push | Direct proxy push |
| Conflict resolution | Local wins (queue-based) | Miniflux is authoritative |
| Offline support | Partial (cached articles) | None (intentional) |
| Sync queue | `freshrss_sync_queue` (shared) | Not used |
| Code complexity | High (931 lines sync.go) | Low (simple proxy handlers) |
