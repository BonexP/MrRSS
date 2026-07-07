# Miniflux API Endpoints

## Base Path

All endpoints are under `/api/miniflux/`.

## Authentication

All endpoints (except `test-connection` and `status`) require `miniflux_enabled = true` in settings.

When proxying to the Miniflux server, the client uses `X-Auth-Token` header with the configured API key.

---

## Endpoints

### 1. GET `/api/miniflux/status`

Get sync status information.

**Response:**
```json
{
  "last_sync_time": "2026-07-02T10:30:00Z",
  "pending_changes": 3,
  "failed_items": 1
}
```

---

### 2. POST `/api/miniflux/test-connection`

Test Miniflux server connectivity. Does **not** require `miniflux_enabled`.

**Response:**
```json
{
  "success": true,
  "version": "2.2.0"
}
```

**Error:**
```json
{
  "success": false,
  "error": "connection refused"
}
```

---

### 3. GET `/api/miniflux/feeds`

List all feeds from the Miniflux server (proxy).

**Response:** Array of Miniflux feed objects:
```json
[
  {
    "id": 1,
    "user_id": 1,
    "title": "My Feed",
    "site_url": "https://example.com",
    "feed_url": "https://example.com/rss",
    "checked_at": "2026-07-02T10:00:00Z",
    "category": { "id": 1, "title": "Tech" },
    "icon": { "feed_id": 1, "icon_id": 1 }
  }
]
```

---

### 4. GET `/api/miniflux/categories`

List categories with feed counts from the Miniflux server.

**Query params:** `?counts=true` (default)

**Response:**
```json
[
  {
    "id": 1,
    "title": "Tech",
    "feed_count": 5,
    "total_unread": 23
  }
]
```

---

### 5. GET `/api/miniflux/counters`

Get read/unread counters per feed.

**Response:**
```json
{
  "reads": { "1": 100, "2": 50 },
  "unreads": { "1": 10, "2": 5 }
}
```

---

### 6. GET `/api/miniflux/articles`

List entries from the Miniflux server with filters.

**Query params:**

| Param | Type | Description |
|-------|------|-------------|
| `feed_id` | int | Filter by feed |
| `category_id` | int | Filter by category |
| `status` | string | `read`, `unread`, `removed` |
| `starred` | bool | Filter starred only |
| `limit` | int | Max results (default 100) |
| `offset` | int | Pagination offset |
| `search` | string | Full-text search query |

**Response:**
```json
{
  "total": 42,
  "entries": [
    {
      "id": 123,
      "user_id": 1,
      "feed_id": 1,
      "title": "Article Title",
      "url": "https://example.com/article",
      "comments_url": "",
      "published_at": "2026-07-01T12:00:00Z",
      "created_at": "2026-07-01T12:00:00Z",
      "status": "read",
      "starred": false,
      "content": "<p>HTML content</p>",
      "author": "Author Name",
      "categories": ["Tech"],
      "feed": { "title": "My Feed", "site_url": "https://example.com" },
      "tags": ["tag1", "tag2"],
      "enclosures": [
        { "url": "https://example.com/podcast.mp3", "mime_type": "audio/mpeg" }
      ]
    }
  ]
}
```

---

### 7. GET `/api/miniflux/articles/detail`

Get a single entry.

**Query params:** `id=<entry_id>`

**Response:** Single Miniflux entry object (same structure as above).

---

### 8. POST `/api/miniflux/articles/status`

Update entry status (read/unread, star/unstar).

**Request body:**
```json
{
  "entry_ids": [123, 456],
  "status": "read",
  "starred": true
}
```

**Response:** `200 OK` on success.

---

### 9. POST `/api/miniflux/feeds/mark-read`

Mark all entries in a feed as read.

**Query params:** `id=<feed_id>`

**Response:** `200 OK` on success.

---

### 10. POST `/api/miniflux/categories/mark-read`

Mark all entries in a category as read.

**Query params:** `id=<category_id>`

**Response:** `200 OK` on success.

---

### 11. POST `/api/miniflux/mark-all-read`

Mark all entries as read.

**Response:** `200 OK` on success.

---

### 12. POST `/api/miniflux/sync`

Start a full bidirectional sync (async, returns immediately).

**Response:**
```json
{
  "status": "sync_started",
  "message": "Miniflux synchronization started"
}
```

**Error:** `400 Bad Request` if Miniflux not enabled or not configured.

---

### 13. POST `/api/miniflux/sync-feed`

Start a single-feed sync (async).

**Query params:** `feed_id=<local_feed_id>`

**Response:**
```json
{
  "status": "sync_started",
  "message": "Feed synchronization started"
}
```

**Error:** `400 Bad Request` if feed not found or not a Miniflux source.

---

### 14. POST `/api/miniflux/feeds` (NOT IMPLEMENTED)

Miniflux feed creation is not exposed through MrRSS. Feeds are created on the Miniflux server side and synced in.

## Routes Registration

Routes are registered in `internal/routes/other_routes.go`:

```go
mux.HandleFunc("/api/miniflux/feeds", ...)
mux.HandleFunc("/api/miniflux/categories", ...)
mux.HandleFunc("/api/miniflux/counters", ...)
mux.HandleFunc("/api/miniflux/articles", ...)
mux.HandleFunc("/api/miniflux/articles/detail", ...)
mux.HandleFunc("/api/miniflux/articles/status", ...)
mux.HandleFunc("/api/miniflux/feeds/mark-read", ...)
mux.HandleFunc("/api/miniflux/categories/mark-read", ...)
mux.HandleFunc("/api/miniflux/mark-all-read", ...)
mux.HandleFunc("/api/miniflux/test-connection", ...)
mux.HandleFunc("/api/miniflux/sync", ...)
mux.HandleFunc("/api/miniflux/sync-feed", ...)
mux.HandleFunc("/api/miniflux/status", ...)
```
