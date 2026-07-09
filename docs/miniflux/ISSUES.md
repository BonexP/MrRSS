# Known Issues - Miniflux Integration

## Status Overview

| # | Issue | Severity | Status |
|---|-------|----------|--------|
| 1 | `client.go.bak` dead file | Low | **Done** |
| 2 | Local/remote feed ID routing mismatch | Medium | **Done** |
| 3 | Deprecated columns `miniflux_entry_id` / `miniflux_item_id` | Low | **Done** |
| 4 | Duplicate feed entries in sidebar | High | **Done** |
| 5 | `FetchAll()` / task manager did not skip Miniflux feeds | Medium | **Done** |
| 6 | `HandleSync` per-instance mutex allowed concurrent syncs | Medium | **Done** |
| 7 | `HandleAddFeed` duplicate check was not Miniflux-aware | Low | **Done** |

The following old issues were resolved by the proxy architecture refactor:

| Old Issue | Resolution |
|-----------|------------|
| Sync queue naming confusion (`freshrss_sync_db.go`) | Miniflux no longer uses the sync queue |
| Immediate sync overscoping | No `performImmediateSync`; status goes direct via proxy |
| `*WithSync` ignores `is_miniflux_source` | No DB-layer sync; proxy handlers handle status directly |

## Issue #1: `client.go.bak` Dead File

**Severity:** Low
**File:** `internal/miniflux/client.go.bak`
**Status:** Done

An unused backup copy of the Miniflux client was present in the repository. It was superseded by `internal/miniflux/client.go` and was removed during the proxy architecture refactor.

## Issue #2: Local/Remote Feed ID Routing Mismatch

**Severity:** Medium
**Files:**
- `frontend/src/stores/app.ts`
- `frontend/src/stores/miniflux.ts`
- `internal/handlers/miniflux/miniflux_handlers.go`

**Status:** Done

### Description

Miniflux feeds are stored as positive local rows in the local `feeds` table. Sidebar selections therefore use local `feeds.id`, while Miniflux API calls require remote `feeds.miniflux_feed_id`.

The older negative-ID heuristic was not enough by itself:

```typescript
function isMinifluxFeedId(id: number): boolean {
  return id < 0;
}
```

### Impact

- Miniflux articles could be treated as local articles, so read/favorite actions might call local article endpoints instead of `/api/miniflux/articles/status`.
- `/api/miniflux/articles` could receive a local feed ID instead of the remote `miniflux_feed_id`.
- Unread counts could show stale local counts for Miniflux feeds instead of Miniflux server counters.

### Fix

The frontend now uses explicit helpers:

```typescript
function isMinifluxFeedId(id: number): boolean {
  if (id < 0) return true;
  const feed = feeds.value.find((f) => f.id === id);
  return feed?.is_miniflux_source === true || (feed?.miniflux_feed_id ?? 0) > 0;
}
```

Related helpers map local feed IDs to remote Miniflux feed IDs for API calls, and remote feed IDs back to local feed IDs for in-memory article display. Negative IDs remain only for in-memory Miniflux article IDs (`article.id = -entry.id`) and unmapped remote feed fallbacks.

Additional fixes:

- `markArticleReadState()` and `setArticleFavoriteState()` route Miniflux entries through `minifluxStore.updateStatus()`.
- `fetchUnreadCounts()` merges Miniflux `/feeds/counters` by mapping remote feed IDs to local feed IDs and subtracting stale local Miniflux counts from the total.
- `fetchFilterCounts()` applies the same mapping for unread filter counts.
- `HandleArticles` excludes Miniflux `removed` entries from normal lists by defaulting to `read` + `unread` upstream status filters when no explicit status is requested.
- Structured diagnostics record local feed ID, remote feed ID, totals, mapping failures, entry count, read/unread/removed counts, request ID, and rollback state.

## Issue #3: Deprecated Columns in Database

**Severity:** Low
**File:** `internal/database/init.go`
**Status:** Done

Since the proxy architecture stores no Miniflux article data locally, the following `articles` columns are no longer needed:

- `miniflux_entry_id`
- `miniflux_item_id`

The `feeds` table columns remain:

- `is_miniflux_source` - used for feed routing
- `miniflux_feed_id` - used for remote feed matching

For existing databases, old article columns may remain but are not written by the proxy flow.

## Issue #4: Duplicate Feed Entries in Sidebar

**Severity:** High
**Files:**
- `internal/database/feed_db.go`
- `internal/database/tags_db.go`
- `internal/miniflux/sync.go`
- `internal/handlers/miniflux/miniflux_handlers.go`
- `frontend/src/stores/app.ts`

**Status:** Done

### Symptoms

After enabling Miniflux integration:

1. Miniflux sync creates feed entries in the local DB with `is_miniflux_source=1` and `miniflux_feed_id=N`.
2. `GetFeeds()` returned `is_miniflux_source=false`, so frontend routing and sync feed matching failed.
3. Standard refresh tried to fetch Miniflux feed RSS URLs directly, storing local duplicate articles.
4. Concurrent sync requests could overlap because the mutex was scoped to each service instance.

### Fixes Applied

| File | Change |
|------|--------|
| `internal/database/feed_db.go` | `GetFeeds()` and `GetFeedByID()` now return `is_miniflux_source` and `miniflux_feed_id` |
| `internal/database/tags_db.go` | `GetFeedsByTag()` now returns Miniflux source fields |
| `internal/feed/fetcher.go` | `FetchAll()` skips Miniflux feeds |
| `internal/feed/task_manager.go` | Queue entry points skip Miniflux feeds |
| `internal/handlers/miniflux/miniflux_handlers.go` | Package-level `syncMutex` serializes sync requests |
| `internal/handlers/feed/feed_handlers.go` | Duplicate feed errors identify existing Miniflux feeds |
| `frontend/src/stores/app.ts` | Removed proxy feed merge from `fetchFeeds()` |

## Issue #5: `FetchAll()` / Task Manager Did Not Skip Miniflux Feeds

**Severity:** Medium
**Files:** `internal/feed/fetcher.go`, `internal/feed/task_manager.go`
**Status:** Done

The standard feed refresh path treated Miniflux proxy feeds as normal RSS feeds and downloaded origin articles locally. The fetcher and task manager now skip feeds where `IsMinifluxSource == true`.

## Issue #6: `HandleSync` Per-Instance Mutex Allowed Concurrent Syncs

**Severity:** Medium
**File:** `internal/handlers/miniflux/miniflux_handlers.go`
**Status:** Done

Each call to `HandleSync` previously created a new `FeedSyncService` with its own mutex. A package-level `syncMutex` now serializes Miniflux feed-list sync requests.

## Issue #7: `HandleAddFeed` Duplicate Check Was Not Miniflux-Aware

**Severity:** Low
**File:** `internal/handlers/feed/feed_handlers.go`
**Status:** Done

The duplicate feed check now reads `is_miniflux_source` from the existing feed and returns a more useful error when the duplicate is already a Miniflux feed.

## Current Priority

No pending Miniflux integration issues are tracked in this file after the local/remote feed ID and unread counter fixes. New issues should include the relevant `request_id` from `logs/debug.log`.
