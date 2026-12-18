# FreshRSS and Miniflux integrations

Configure each integration separately under **Settings → Plugins**. Both may be enabled at the same time. Each integration has its own server root URL, credentials, sync button, schedule, and last-sync time.

- **FreshRSS** uses the Google Reader-compatible API with its username and API password.
- **Miniflux** uses the native Miniflux REST API v1 with an API key created under **Miniflux → Settings → API Keys**. Its Google Reader API does not need to be enabled. Miniflux 2.0.24 or newer is recommended because normal syncs filter out `removed` entries with repeated status filters.

Global refresh syncs each enabled reader. A subscription's context-menu sync and article read/favorite changes go only to the reader that owns it. Identical feed URLs, article URLs, and remote identifiers from different readers remain separate local records. Disabling an integration removes only that integration's locally synchronized data, after the existing confirmation.

Miniflux syncs subscriptions and active articles into local storage for offline reading and the usual search and filtering features. Native Miniflux feed and entry IDs are stored in the existing `freshrss_stream_id` and `freshrss_item_id` compatibility columns. Read/unread changes are pushed through the native entries endpoint; favorite changes first check the entry's current remote state and only toggle the bookmark when needed, so failed-request retries do not invert favorites. Failed immediate updates remain in the provider-scoped queue for the next sync.

## Upgrade behavior

Older builds configured Miniflux through Google Reader credentials. Those credentials cannot be converted into a native API key. A one-time migration preserves the server URL, last-sync time, subscriptions, articles, reading state, favorites, read-later membership, and queued changes, assigns existing synced feeds to the `miniflux` provider, and disables Miniflux until an API key is entered. The unusable old `miniflux_username` and `miniflux_api_password` values are cleared. FreshRSS settings and data are not changed.

## API endpoints

The existing `/api/freshrss/{sync,sync-feed,status}` endpoints address FreshRSS only. Miniflux uses `/api/miniflux/{sync,sync-feed,status}` with the same request and response shapes. The legacy `is_freshrss_source` feed flag continues to mean a remotely managed subscription; `sync_provider` identifies its owning reader. Local feeds have the flag set to false. For Miniflux, `stream_id` in a single-feed sync is the native Miniflux feed ID.

## 中文说明

在**设置 → 插件**中分别配置 FreshRSS 和 Miniflux，可同时启用。两边各自保存服务器根地址、凭据、同步按钮、定时同步和上次同步时间。

- **FreshRSS** 使用 Google Reader 兼容 API，填写用户名和 API 密码。
- **Miniflux** 使用原生 Miniflux REST API v1 和 API 密钥，密钥在 **Miniflux → 设置 → API 密钥** 中创建，无需开启 Miniflux 的 Google Reader API。建议使用 Miniflux 2.0.24 或更高版本，因为普通同步使用重复状态过滤排除 `removed` 条目。

全局刷新会同步所有已启用的集成。单个订阅的同步以及文章的已读、收藏状态只会回传给所属服务；同名、同 URL 或相同远端 ID 的订阅及文章不会跨服务合并。关闭某个集成只清理该集成自己的本地同步数据（沿用现有确认提示）。

Miniflux 同步会把订阅和有效文章保存到本地，以便离线阅读并复用现有的搜索、过滤等功能。原生 Miniflux 的订阅 ID 和文章 ID 继续保存在现有的 `freshrss_stream_id`、`freshrss_item_id` 兼容字段中。已读/未读通过原生 entries 接口推送；收藏会先查询远端当前状态，仅在需要时切换 bookmark，因此请求失败重试不会把收藏状态反过来。即时推送失败的更改仍会留在按 provider 隔离的队列中等待下次同步。

## 升级行为

旧版本通过 Google Reader 凭据配置 Miniflux，这些凭据无法自动转换为原生 API 密钥。一次性迁移会保留服务器地址、上次同步时间、订阅、文章、阅读状态、收藏、稍后阅读和待同步队列，把已有同步订阅归属到 `miniflux` provider，并暂时停用 Miniflux，等待用户填写 API 密钥后重新启用；同时清除无法复用的旧 `miniflux_username`、`miniflux_api_password`。FreshRSS 的配置和数据不受影响。

## 接口说明

`/api/freshrss/{sync,sync-feed,status}` 只用于 FreshRSS。Miniflux 使用 `/api/miniflux/{sync,sync-feed,status}`，请求和响应结构相同。旧的 `is_freshrss_source` 字段仍表示由外部阅读器管理的订阅，具体归属由 `sync_provider` 区分；本地订阅该字段为 false。Miniflux 的单订阅同步中，`stream_id` 为原生 Miniflux 订阅 ID。
