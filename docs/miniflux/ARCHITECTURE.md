# Miniflux Architecture

## Design Goals

1. **Miniflux is the source of truth** — all article data lives on the Miniflux server
2. **Real-time proxy** — article browsing queries Miniflux API directly, no stale cache
3. **Direct status push** — read/star changes go straight to Miniflux without local round-trips
4. **Minimal local state** — only feed metadata is cached locally (for sidebar performance)
5. **Resilient** — network errors are handled gracefully; failed pushes are resyncable

## Core Components

### `Client` (`internal/miniflux/client.go`)

Full Miniflux REST API v1 wrapper (~30 endpoints). All proxy and sync operations go through this client.

Key characteristics:
- `X-Auth-Token` header injection for all requests
- `X-Request-ID` propagation from MrRSS API requests to client logs
- JSON encode/decode with proper error handling
- Context-based timeout propagation
- Structured request path, HTTP status, and duration logging without credentials or response bodies
- No local state beyond connection configuration

### Proxy Handlers (`internal/handlers/miniflux/miniflux_handlers.go`)

HTTP handlers that directly proxy requests to the Miniflux server. These are the primary means of data access:

| Handler | Proxied Miniflux Endpoint | Purpose |
|---------|--------------------------|---------|
| `HandleFeeds` | `GET /v1/feeds` | Feed list for sidebar |
| `HandleCategories` | `GET /v1/categories?counts=true` | Categories with feed counts |
| `HandleCounters` | `GET /v1/feeds/counters` | Unread/read counters |
| `HandleArticles` | `GET /v1/entries` | Article list with filters |
| `HandleArticle` | `GET /v1/entries/:id` | Single article detail |
| `HandleUpdateStatus` | `PUT /v1/entries` | Bulk read/star update |
| `HandleMarkFeedRead` | `PUT /v1/feeds/:id/mark-all-as-read` | Mark feed read |
| `HandleMarkCategoryRead` | `PUT /v1/categories/:id/mark-all-as-read` | Mark category read |
| `HandleMarkAllRead` | `PUT /v1/users/:id/mark-all-as-read` | Mark all read |

### Feed List Syncer (`internal/miniflux/feed_sync.go`)

A lightweight periodic syncer that keeps the local `feeds` table in sync with Miniflux:

```
GET /v1/feeds
  → match by feed_url among Miniflux-source rows only
  → insert new feeds (is_miniflux_source=1)
  → update title/category changes
  → remove feeds deleted on server (if no local articles)
```

This is the **only** background sync operation. No article data is ever pulled or stored locally.

### Frontend (`frontend/src/stores/miniflux.ts` + `app.ts`)

The frontend routes Miniflux feeds through the proxy automatically for **article browsing**,
while the **sidebar feed list** comes from the local `feeds` table (which includes Miniflux feeds
written by `FeedSyncService`).

**Feed list display:**
```
fetchFeeds() in app.ts
  → GET /api/feeds (local DB)
  → returns ALL feeds including Miniflux feeds (is_miniflux_source=1)
  → displayed in sidebar without duplication
```

**Article browsing (when a Miniflux feed or an exclusively Miniflux category is selected):**
```
Miniflux feed or category selected in sidebar
  → app.ts detects is_miniflux_source
  → routes to minifluxStore.fetchEntries()
  → converts MinifluxEntry → Article in memory
  → displays in standard article list UI
```

## Data Flows

### Browsing Flow (Read path)

```
User clicks a Miniflux feed or an exclusively Miniflux category in sidebar
  │
  ▼
fetchArticles() in app.ts
  ├── Detects is_miniflux_source from feed object
  ├── Calls minifluxStore.fetchEntries({feed_id, limit, offset, status})
  │     └── GET /api/miniflux/articles?feed_id=N&limit=50
  │           └── HandleArticles handler
  │                 └── client.GetEntries(ctx, EntryFilter{FeedID: N})
  │                       └── GET https://miniflux.example.org/v1/entries?feed_id=N&limit=50
  │                             └── Miniflux returns entries JSON
  │
  └── convertMinifluxEntryToArticle() → Article[] (in-memory only)
        └── Display in ArticleList component
```

### Status Push Flow (Write path)

```
User toggles read/star
  │
  ▼
useArticleActions.ts
  ├── Calls minifluxStore.updateStatus([entryID], status, starred)
  │     └── POST /api/miniflux/articles/status
  │           └── HandleUpdateStatus handler
  │                 └── client.UpdateEntries(ctx, entryIDs, status, starred)
  │                       └── PUT https://miniflux.example.org/v1/entries
  │                             └── Miniflux confirms update
  │
  └── Local UI state updated optimistically
        └── No database round-trip
```

### Feed List Sync Flow

```
On startup or interval
  │
  ▼
feed_sync.go: SyncFeeds(ctx)
  ├── client.GetFeeds(ctx) → []MinifluxFeed
  │
  └── For each Miniflux feed:
        ├── Match by feed_url among Miniflux-source rows only
        │   ├── Found → update title, site_url, category, checked_at
        │   └── Not found → INSERT new feed
        │         (is_miniflux_source = 1, miniflux_feed_id = MF.ID)
        │
        └── For each local feed with is_miniflux_source=1:
              └── Not in Miniflux list → DELETE (safe if no local articles)
```

## Database Schema

### feeds table (Miniflux columns only)

```sql
is_miniflux_source  BOOLEAN DEFAULT 0   -- 1 = synced from Miniflux
miniflux_feed_id    INTEGER DEFAULT 0   -- Miniflux server feed ID
```

No Miniflux-specific columns exist on the `articles` table. Articles are never stored locally.

## Current Routing and Counts

- Sidebar selections use local `feeds.id`.
- Miniflux article-list and mark-feed-read requests use remote `feeds.miniflux_feed_id`.
- In-memory Miniflux articles use `article.id = -entry.id`; `article.feed_id` is the mapped local feed ID when available.
- `HandleArticles` defaults to upstream `read` + `unread` status filters when no explicit status is requested, so `removed` entries are excluded from normal lists.
- `fetchUnreadCounts()` merges local article counts with `/api/miniflux/counters`, subtracting stale local Miniflux counts before adding remote Miniflux totals.

## Logging

- Backend logs use the unified `internal/logging` package and append to `logs/debug.log`.
- `internal/miniflux/logger.go` is a compatibility shim that writes to the same unified logger.
- Frontend Miniflux API calls use `fetchWithRequestId()` and send `X-Request-ID`.
- `/api/logs/frontend` records structured frontend diagnostic events in the backend log.
- `miniflux_diagnostic_logging` enables detailed local/remote feed mapping and unread counter diagnostics.

## Error Handling

| Error | Behavior |
|-------|----------|
| Connection refused | Feed list sync fails silently; proxy handlers return HTTP 500 |
| Authentication failure | `miniflux_enabled` setting has no effect; handlers return 400 |
| Timeout (30s) | Single request fails; user retries |
| Network offline | Proxy handlers return error; no article caching to fall back on |

Since there is no local article cache, **offline browsing of Miniflux feeds is not supported**. This is an intentional trade-off:
- Miniflux serves as the dedicated RSS server and should be reachable
- Local storage is reserved for non-Miniflux feeds
- Mobile or offline use cases should be handled by Miniflux itself

## Security

- **API key encryption**: Stored encrypted via `crypto.Encrypt()`/`Decrypt()`
- **TLS**: Relies on Miniflux server HTTPS; Go standard TLS handling
- **No credentials in logs**: API keys are never logged
- **No article bodies in logs**: Article content and full response bodies are intentionally excluded from diagnostic fields
- **No data exposure**: Miniflux data is never persisted locally, reducing attack surface
