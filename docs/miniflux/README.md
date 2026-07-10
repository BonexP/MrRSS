# Miniflux Integration — MrRSS

Proxy-based integration — Miniflux serves as the source of truth for all article data.

## Overview

MrRSS treats Miniflux as the primary RSS server. Instead of duplicating article data locally, the client queries Miniflux in real-time through a proxy layer:

- **Browse**: Article lists, feeds, and categories are fetched live from Miniflux API
- **Status sync**: Read/star changes are pushed directly to Miniflux
- **Feed list cache**: Only feed names and IDs are cached locally for sidebar performance

## Features

- **Real-time proxy browsing** — browse Miniflux feeds and articles directly, no local storage
- **Feed list synchronization** — lightweight sync of feed names/categories for sidebar display
- **Direct status push** — read/star changes sent straight to Miniflux
- **Full Miniflux API access** — feeds, categories, counters, entries via proxy endpoints

## Documentation

| Document | Description |
|----------|-------------|
| [ARCHITECTURE.md](ARCHITECTURE.md) | Proxy architecture and component design |
| [API.md](API.md) | REST API endpoints reference |
| [DATA_FLOW.md](DATA_FLOW.md) | Data flow: browsing, sync, and status push |
| [SYNC_FLOW.md](SYNC_FLOW.md) | Sync lifecycle (feed list, proxy browsing, status push) |
| [ISSUES.md](ISSUES.md) | Known issues and planned fixes |
| [miniflux_api.html](miniflux_api.html) | Official Miniflux API v1 reference |

## Key Files

| File | Purpose |
|------|---------|
| `internal/miniflux/client.go` | Miniflux REST API v1 client (all endpoints) |
| `internal/miniflux/feed_sync.go` | Feed list syncer (lightweight, no article data) |
| `internal/miniflux/logger.go` | Compatibility logger routed into the unified app log |
| `internal/handlers/miniflux/miniflux_handlers.go` | HTTP proxy handlers (12 registered endpoints) |
| `internal/routes/other_routes.go` | Route registration for `/api/miniflux/*` |
| `frontend/src/stores/miniflux.ts` | Pinia store |
| `frontend/src/utils/logger.ts` | Structured frontend logger and `X-Request-ID` fetch helper |
| `frontend/src/components/modals/settings/plugins/MinifluxSettings.vue` | Settings UI |

## Settings

Schema-generated settings stored in `settings_schema.json`:

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `miniflux_enabled` | bool | false | Enable Miniflux integration |
| `miniflux_server_url` | string | "" | Miniflux server endpoint |
| `miniflux_api_key` | string (encrypted) | "" | API key |
| `miniflux_last_sync_time` | string | "" | Last feed list sync timestamp |
| `miniflux_auto_sync_interval` | int | 30 | Feed list auto-sync interval (minutes) |
| `miniflux_sync_on_startup` | bool | true | Sync feed list on application start |
| `miniflux_diagnostic_logging` | bool | false | Enable detailed Miniflux count/mapping diagnostics |
| `log_level` | string | `info` | Unified backend/frontend log level |

## Diagnostics

- Backend and Miniflux integration logs are written to the unified `logs/debug.log`.
- Frontend Miniflux requests use `X-Request-ID`; the same request ID is returned by the API middleware and included in backend/frontend log events.
- Detailed unread counter and local/remote feed mapping diagnostics are controlled by `miniflux_diagnostic_logging`.
- Logs must not include API keys, passwords, authorization headers, article bodies, or full response bodies.

## Architecture (Quick Summary)

```
┌─────────────────────────────────────────────────────────────┐
│                      MrRSS                                   │
│                                                              │
│  Frontend (Vue)                                              │
│    │                                                         │
│    ├── fetchFeeds()  ──► GET /api/miniflux/feeds            │
│    ├── fetchEntries() ─► GET /api/miniflux/articles         │
│    └── updateStatus() ─► POST /api/miniflux/articles/status │
│                                                              │
│         │              (Proxy Handlers)                      │
│         ▼                                                    │
│  Miniflux Client (internal/miniflux/client.go)               │
└───────────┬─────────────────────────────────────────────────┘
            │  HTTP REST (X-Auth-Token)
            ▼
┌──────────────────────────────────────┐
│         Miniflux Server              │
│  - feeds / categories / entries      │
│  - counters / status                 │
└──────────────────────────────────────┘

Local SQLite (minimal):
  - feeds table: id, title, feed_url, miniflux_feed_id, is_miniflux_source
  - (no article data stored locally)
```
