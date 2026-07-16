# Data Flow: MrRSS ↔ Miniflux

This document traces how data moves between MrRSS and the Miniflux server.

## Architecture Diagram

```
                    MrRSS                               Miniflux Server
                    ──────                              ──────────────
  ┌──────────────────────────────────────┐                 ┌────────────────┐
  │          Frontend (Vue)              │                 │                │
  │                                      │                 │  feeds         │
  │  fetchArticles() ────────────────────┼───GET /v1/entries│  categories    │
  │                                      │                 │  entries       │
  │  fetchArticleContent() ──────────────┼───GET /v1/entries│  counters      │
  │                                      │                 │                │
  │  updateStatus() ─────────────────────┼───PUT /v1/entries│                │
  │                                      │  (X-Auth-Token)  │                │
  └─────────────┬────────────────────────┘                 └────────────────┘
                │
                │ fetchFeeds() → GET /api/feeds (local DB only)
                ▼
  ┌──────────────────────────────────────┐
  │        Local SQLite                  │
  │                                      │
  │  feeds (including Miniflux):         │
  │  ├── id                             │
  │  ├── title                          │
  │  ├── feed_url                       │
  │  ├── site_url                       │
  │  ├── category_id                    │
  │  ├── is_miniflux_source             │
  │  └── miniflux_feed_id               │
  │                                      │
  │  (no Miniflux articles stored)      │
  └──────────────────────────────────────┘
```

## Feed List Sync Flow (Local ← Server)

The only data that flows from Miniflux into local storage is the feed list metadata.

Each remote feed is matched only against local rows marked as Miniflux sources. A local or FreshRSS subscription with the same URL remains a separate record.

```
Interval or startup trigger
  │
  ▼
SyncFeeds()
  │
  ├── GET /v1/feeds
  │   └── Returns: [{id, title, feed_url, site_url, category, icon, checked_at}, ...]
  │
  └── For each feed in response:
        │
        ├── Match by feed_url in local feeds table ────────────────────┐
        │   │                                                          │
        │   ├── Found → UPDATE:                                        │
        │   │   title = mf.title                                       │
        │   │   site_url = mf.site_url                                 │
        │   │   category_id = mapCategory(mf.category.title)            │
        │   │   last_fetched_at = mf.checked_at                         │
        │   │                                                          │
        │   └── Not found → INSERT:                                    │
        │       feed_url = mf.feed_url                                 │
        │       title = mf.title                                       │
        │       site_url = mf.site_url                                 │
        │       is_miniflux_source = 1                                 │
        │       miniflux_feed_id = mf.id                               │
        │       category_id = mapCategory(mf.category.title)            │
        │                                                              │
        └── After loop:                                                │
            DELETE FROM feeds                                           │
            WHERE is_miniflux_source = 1                                │
              AND miniflux_feed_id NOT IN (pulled IDs)                  │
              AND id NOT IN (SELECT DISTINCT feed_id FROM articles)     │
            (safety: only delete if no local articles reference it)     │
```

## Feed List Display Flow (Frontend from Local DB)

The sidebar feed list is sourced exclusively from the local `feeds` table.
Miniflux feeds are written there by `FeedSyncService`, so the proxy is **not** used for feed display.

```
fetchFeeds() in app.ts
  │
  ├── GET /api/feeds (local DB)
  │   └── Returns ALL feeds including Miniflux feeds (is_miniflux_source=1)
  │
  └── Display in SidebarFeed list
        ├── Miniflux feed: marked as source (Miniflux badge), locked against edit
        └── Local feed: normal, editable
```

When the user clicks a Miniflux feed or an exclusively Miniflux category, the `is_miniflux_source` field on the feed objects
triggers proxy-routed browsing (see Browsing Flow below).

## Browsing Flow (Frontend ← Server via Proxy)

No local storage is involved in article browsing.

```
User clicks a Miniflux feed or an exclusively Miniflux category
  │
  ▼
fetchArticles() in app.ts
  │
  ├── 1. Detect is_miniflux_source from feed object
  │
  ├── 2. Build filter params (feed_id, limit, offset, status, starred)
  │
  ├── 3. GET /api/miniflux/articles?feed_id=N&limit=50&offset=0
  │       └── Backend proxies to:
  │             GET https://miniflux.example.org/v1/entries?feed_id=N&limit=50&offset=0
  │             └── Response: {total: N, entries: [{id, title, url, status, starred, ...}]}
  │
  └── 4. convertMinifluxEntryToArticle() in memory
        └── Display in ArticleList component
```

## Status Push Flow (Frontend → Server via Proxy)

```
User toggles read/star on a Miniflux article
  │
  ▼
useArticleActions.ts / useArticleDetail.ts
  │
  ├── 1. Check is_miniflux_source from article.feed_id
  │
  ├── 2. Get Miniflux entry_id (held in memory from proxy response)
  │
  ├── 3. POST /api/miniflux/articles/status
  │       Body: {entry_ids: [miniflux_entry_id], status: "read", starred: true/false}
  │       └── Backend proxies to:
  │             PUT https://miniflux.example.org/v1/entries
  │             Body: {entry_ids: [...], status: "read", starred: true}
  │
  └── 4. Update local UI state optimistically
        └── No database change needed
```

## Current Browsing Notes

- The sidebar and article display use local `feeds.id` for mapped Miniflux feeds.
- `/api/miniflux/articles` receives the remote `feeds.miniflux_feed_id`, not the local feed ID.
- When no `status` query parameter is present, the backend sends repeated Miniflux `status=read&status=unread` filters. This keeps `removed` entries out of normal article lists while still allowing explicit status-filtered requests.
- Read/favorite changes are optimistic; if the Miniflux status request returns failure, the frontend rolls back the local state where supported.

## Data Mapping

### Feed Mapping (local cache)

| Local Feed Field | Source | Notes |
|------------------|--------|-------|
| `title` | Miniflux `Feed.Title` | Overwritten on feed sync |
| `feed_url` | Miniflux `Feed.FeedURL` | Immutable, used for identity matching |
| `site_url` | Miniflux `Feed.SiteURL` | Overwritten on feed sync |
| `category_id` | Miniflux `Feed.Category` | Mapped by category title |
| `is_miniflux_source` | Set by syncer | Always 1 |
| `miniflux_feed_id` | Miniflux `Feed.ID` | Foreign key to Miniflux server |

### In-Memory Article Mapping (not persisted)

| Article display field | Source | Notes |
|-----------------------|--------|-------|
| `title` | Miniflux `Entry.Title` | From proxy response |
| `url` | Miniflux `Entry.URL` | From proxy response |
| `content` | Miniflux `Entry.Content` | From proxy response |
| `is_read` | Miniflux `Entry.Status == "read"` | From proxy response |
| `is_favorite` | Miniflux `Entry.Starred` | From proxy response |
| `published_at` | Miniflux `Entry.PublishedAt` | From proxy response |
| `id` | `-Miniflux Entry.ID` | Negative ID distinguishes in-memory proxy entries from local DB articles |
| `feed_id` | Local feed `id`, fallback `-Entry.FeedID` | Local ID is used when `miniflux_feed_id` is mapped; negative fallback is only for unmapped remote feeds |
| `miniflux_entry_id` | Miniflux `Entry.ID` | Held in memory for status push |

## Unread Counter Merge

Unread counts combine local article counts and Miniflux server counters:

1. Fetch local counts from `/api/articles/unread-counts`.
2. Fetch Miniflux counters from `/api/miniflux/counters`.
3. Remove stale local counts for feeds marked `is_miniflux_source`.
4. Map each remote Miniflux feed ID to its local feed ID through `miniflux_feed_id`.
5. Set the merged total to `local_total - local_miniflux_unread_total + remote_miniflux_unread_total`.

The unread filter count uses the same remote-to-local feed mapping. If `miniflux_diagnostic_logging` is enabled, logs include mapped feed counts, unmapped remote feed IDs, local totals, remote totals, and merged totals.

## No Queue Needed

Because status changes are pushed directly to the Miniflux server (not routed through a local sync queue), there is no queue mechanism for Miniflux operations. If a push fails:

1. The UI state is still updated optimistically
2. The next feed list sync or manual refresh will re-read the correct state from Miniflux
3. No data is lost — the Miniflux server's state is authoritative
