# Known Issues — Miniflux Integration

## Status Overview

| # | Issue | Severity | Status |
|---|-------|----------|--------|
| 1 | `client.go.bak` dead file | Low | **Done** |
| 2 | Fragile feed ID heuristic (`id < 0`) | Medium | Pending |
| 3 | Deprecated columns `miniflux_entry_id` / `miniflux_item_id` | Low | **Done** |
| 4 | Duplicate feed entries in sidebar — **proxy merge was removed, but `GetFeeds()` missing `is_miniflux_source` caused feedMap to never match** | High | **Done** |
| 5 | `FetchAll()` / task manager doesn't skip Miniflux feeds | Medium | **Done** |
| 6 | `HandleSync` — per-instance mutex allows concurrent syncs | Medium | **Done** |
| 7 | `HandleAddFeed` duplicate check not Miniflux-aware | Low | **Done** |

The following issues were **resolved by the proxy architecture refactor**:

| Old Issue | Resolution |
|-----------|------------|
| Sync queue naming confusion (`freshrss_sync_db.go`) | Miniflux no longer uses the sync queue |
| Immediate sync overscoping | No `performImmediateSync` — status goes direct via proxy |
| `*WithSync` ignores `is_miniflux_source` | No DB-layer sync — proxy handlers handle status directly |

---

## Issue #1: `client.go.bak` Dead File

**Severity:** Low
**File:** `internal/miniflux/client.go.bak` (539 lines)
**Status:** Done (removed in proxy architecture refactor)

### Description

A backup/older version of `client.go` was present in the repository. It was superseded by the 1365-line `client.go` and was never imported or referenced anywhere.

### Fix

Removed: `rm internal/miniflux/client.go.bak`

---

## Issue #2: Fragile Feed ID Heuristic in Frontend

**Severity:** Medium
**File:** `frontend/src/stores/app.ts` (function `isMinifluxFeedId`)
**Status:** Pending

### Description

The frontend uses negative IDs as a heuristic to determine if a feed is from Miniflux:

```typescript
function isMinifluxFeedId(id: number): boolean {
    return id < 0;
}
```

Now that `GetFeeds()` properly returns `is_miniflux_source`, the heuristic can be replaced with an explicit field check.

### Impact

- Code is harder to reason about — relies on an implicit convention
- If feed conversion logic changes without updating `isMinifluxFeedId`, routing breaks silently
- Miniflux articles could be treated as local articles, or vice versa

### Fix (Recommended)

Replace heuristic with explicit field check:

```typescript
function isMinifluxFeedId(id: number): boolean {
    if (id < 0) return true;
    const feed = feeds.value.find(f => f.id === id);
    return feed?.is_miniflux_source === true;
}
```

This already exists but only triggers when `id >= 0`. The negative ID fallback handles the proxy article case (`feed_id < 0`).

---

## Issue #3: Deprecated Columns in Database

**Severity:** Low
**File:** `internal/database/init.go` (lines 96-105)
**Status:** Done (columns removed in proxy architecture refactor)

### Description

Since the proxy architecture stores no Miniflux article data locally, the following columns on the `articles` table were no longer needed:
- `miniflux_entry_id INTEGER DEFAULT 0` — never used
- `miniflux_item_id INTEGER DEFAULT 0` — no longer used after removing local article storage

The `feeds` table columns remain:
- `is_miniflux_source BOOLEAN DEFAULT 0` — **kept** (used for feed routing)
- `miniflux_feed_id INTEGER DEFAULT 0` — **kept** (used for feed matching)

### Fix

Removed the article column migrations from `init.go`. For existing databases, the columns remain but are never written to.

---

## Issue #4: Duplicate Feed Entries in Sidebar

**Severity:** High
**Files:**
- `internal/database/feed_db.go` — `GetFeeds()` SELECT missing `is_miniflux_source`, `miniflux_feed_id`
- `internal/database/tags_db.go` — `GetFeedsByTag()` SELECT missing the same columns
- `internal/miniflux/sync.go` — feedMap never matched Miniflux feeds
- `internal/handlers/miniflux/miniflux_handlers.go` — per-instance mutex
- `frontend/src/stores/app.ts` — proxy merge (removed earlier)
**Status:** Done

### Symptoms

After enabling Miniflux integration:
1. Clicking Miniflux sync creates feed entries in local DB (with correct `is_miniflux_source=1`, `miniflux_feed_id=N`)
2. Clicking main page refresh triggers another sync + standard `FetchAll()`
3. The sidebar shows feeds but `is_miniflux_source` is always `false` from the API → feedMap matching fails → sync always reprocesses every feed
4. `FetchAll()` tries to fetch Miniflux feed RSS URLs directly, downloading articles locally instead of using the proxy
5. Under concurrent syncs (mutex was per-instance), `AddFeed()` could create duplicate rows

### Root Cause Chain

```
1. GetFeeds() SELECT didn't include is_miniflux_source / miniflux_feed_id
   └─ All feeds returned with IsMinifluxSource=false (Go zero value)
      ├─ createFeedsFromServer() feedMap key = {URL, false}
      │  └─ lookup key = {URL, true} → never matches
      │     └─ Every sync falls to CREATE path → AddFeed() URL-based dedup
      │        └─ Does not produce DB duplicates, but wastes CPU
      │
      ├─ FetchAll() includes Miniflux feeds in standard refresh
      │  └─ Downloads RSS directly → local articles stored
      │     └─ Article duplication (local RSS + Miniflux proxy)
      │
      └─ Frontend isMinifluxFeedId() always returns false
         └─ Correct context menu / article routing never triggers
```

### Fixes Applied

| # | File | Change |
|---|------|--------|
| F1 | `internal/database/feed_db.go` | `GetFeeds()` SELECT added `COALESCE(is_miniflux_source, 0)` + `COALESCE(miniflux_feed_id, 0)`, Scan added `&f.IsMinifluxSource` + `&f.MinifluxFeedID` |
| F1b | `internal/database/feed_db.go` | `GetFeedByID()` SELECT and Scan updated similarly |
| F1c | `internal/database/tags_db.go` | `GetFeedsByTag()` SELECT and Scan updated similarly |
| F2 | `internal/feed/fetcher.go` | `FetchAll()` filters out feeds where `IsMinifluxSource == true` |
| F2b | `internal/feed/task_manager.go` | `AddToQueueHead()`, `AddToQueueTail()`, `AddGlobalRefresh()`, `ExecuteImmediately()` all skip Miniflux feeds |
| F3 | `internal/handlers/miniflux/miniflux_handlers.go` | Package-level `syncMutex` serializes concurrent `HandleSync` calls |
| F4 | `internal/handlers/feed/feed_handlers.go` | `HandleAddFeed` duplicate check returns `is_miniflux_source` for better error reporting |
| F5 | `frontend/src/stores/app.ts` | Proxy feed merge removed from `fetchFeeds()` (done previously) |

### How It Works Now

```mermaid
sequenceDiagram
    participant User
    participant Sidebar
    participant AppStore
    participant API as /api/feeds
    participant DB as Local SQLite
    participant Sync as FeedSyncService
    participant Proxy as /api/miniflux/feeds
    participant Miniflux as Miniflux Server

    User->>Sync: Click "Miniflux Sync"
    Sync->>Miniflux: GET /feeds (API Key)
    Miniflux-->>Sync: feeds[]
    Sync->>DB: AddFeed/UpdateMinifluxFeedID
    Note over DB: is_miniflux_source=1, miniflux_feed_id=N

    User->>Sidebar: Click "Refresh"
    Sidebar->>AppStore: fetchFeeds()
    AppStore->>API: GET /api/feeds
    API->>DB: GetFeeds()
    Note over DB: Now returns is_miniflux_source=true!
    DB-->>API: feeds[]
    API-->>AppStore: feeds (with is_miniflux_source)
    AppStore->>Sidebar: store.feeds = data

    Sidebar->>Sidebar: isMinifluxFeedId() checks is_miniflux_source
    Note over Sidebar: Correctly identifies Miniflux feeds
```

### Prevention

- `uq_feeds_url_source` UNIQUE index on `(url, is_miniflux_source, is_freshrss_source)` prevents DB-level duplicates
- `syncMutex` in `miniflux_handlers.go` serializes sync requests
- `AddFeed()` sameSource check (based on `is_freshrss_source` only) prevents local ↔ Miniflux duplication for same-URL feeds

---

## Issue #5: `FetchAll()` / Task Manager Doesn't Skip Miniflux Feeds

**Severity:** Medium
**Files:** `internal/feed/fetcher.go`, `internal/feed/task_manager.go`
**Status:** Done

### Description

The standard feed refresh (`FetchAll()`) and task manager (`AddToQueueHead`, `AddToQueueTail`, `AddGlobalRefresh`, `ExecuteImmediately`) did not check for `IsMinifluxSource`, causing Miniflux proxy feeds to be treated as regular RSS feeds. Their RSS URLs were fetched directly, downloading articles from the origin server instead of routing through the Miniflux proxy.

### Fix

Added `feed.IsMinifluxSource` checks alongside the existing `feed.IsFreshRSSSource` checks in all four task manager entry points and in `FetchAll()`. Miniflux feeds are now excluded from standard RSS fetching.

---

## Issue #6: `HandleSync` Per-Instance Mutex Allows Concurrent Syncs

**Severity:** Medium
**File:** `internal/handlers/miniflux/miniflux_handlers.go`
**Status:** Done

### Description

Each call to `HandleSync` created a new `FeedSyncService` instance, each with its own `sync.Mutex`. Two concurrent sync calls from `refreshFeeds()` could run simultaneously, both calling `AddFeed()` for the same set of URLs, potentially creating duplicate rows.

### Fix

Added a package-level `syncMutex` that is acquired by the goroutine before performing the sync. Concurrent sync requests are serialized — the second request blocks until the first completes.

---

## Issue #7: `HandleAddFeed` Duplicate Check Not Miniflux-Aware

**Severity:** Low
**File:** `internal/handlers/feed/feed_handlers.go`
**Status:** Done

### Description

The duplicate feed check in `HandleAddFeed` only checked `is_freshrss_source`, giving unhelpful error messages when a feed with the same URL already existed as a Miniflux proxy feed.

### Fix

The check now also reads `is_miniflux_source` from the existing feed and includes it in the error message (e.g., "feed with this URL already exists as a Miniflux feed").

---

## Issue Summary

| # | Issue | Files | Severity | Status |
|---|-------|-------|----------|--------|
| 1 | `client.go.bak` dead file | `internal/miniflux/client.go.bak` | Low | **Done** |
| 2 | Feed ID heuristic via negative IDs | `frontend/src/stores/app.ts` | Medium | Pending |
| 3 | Deprecated article columns | `internal/database/init.go` | Low | **Done** |
| 4 | Duplicate feed entries — root cause: `GetFeeds()` missing columns | Multiple (see above) | **High** | **Done** |
| 5 | `FetchAll()` / task manager skips Miniflux feeds | `fetcher.go`, `task_manager.go` | Medium | **Done** |
| 6 | `HandleSync` per-instance mutex | `miniflux_handlers.go` | Medium | **Done** |
| 7 | `HandleAddFeed` duplicate check not Miniflux-aware | `feed_handlers.go` | Low | **Done** |

## Priority Order

1. **#2** (Medium) — Replace negative ID heuristic with `is_miniflux_source` field check
