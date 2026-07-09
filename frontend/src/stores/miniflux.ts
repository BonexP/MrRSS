import { defineStore } from 'pinia';
import { ref } from 'vue';
import type { MinifluxFeed, MinifluxCategory, MinifluxEntry, MinifluxEntriesResponse, MinifluxCounters } from '@/types/models';
import { createLogger, fetchWithRequestId } from '@/utils/logger';

export interface MinifluxArticleFilter {
  feed_id?: number;
  category_id?: number;
  status?: string;
  starred?: boolean;
  limit?: number;
  offset?: number;
  search?: string;
}

export const useMinifluxStore = defineStore('miniflux', () => {
  const logger = createLogger('Miniflux Store');
  const feeds = ref<MinifluxFeed[]>([]);
  const categories = ref<MinifluxCategory[]>([]);
  const counters = ref<MinifluxCounters>({ reads: {}, unreads: {} });
  const entries = ref<MinifluxEntry[]>([]);
  const totalEntries = ref(0);
  const isLoading = ref(false);
  const isEnabled = ref(false);

  async function fetchFeeds(): Promise<MinifluxFeed[]> {
    let requestID = '';
    try {
      const result = await fetchWithRequestId('/api/miniflux/feeds');
      const res = result.response;
      requestID = result.requestID;
      if (!res.ok) {
        if (res.status === 400) {
          logger.info('fetchFeeds not enabled', { status: res.status }, requestID);
          isEnabled.value = false;
        } else {
          logger.error('fetchFeeds failed', { status: res.status, status_text: res.statusText }, requestID);
        }
        return [];
      }
      const data: MinifluxFeed[] = await res.json();
      feeds.value = data;
      isEnabled.value = true;
      logger.info('fetchFeeds completed', { feed_count: data.length }, requestID);
      return data;
    } catch (e) {
      logger.error('fetchFeeds error', { error: String(e) }, requestID);
      return [];
    }
  }

  async function fetchCategories(): Promise<MinifluxCategory[]> {
    let requestID = '';
    try {
      const result = await fetchWithRequestId('/api/miniflux/categories');
      const res = result.response;
      requestID = result.requestID;
      if (!res.ok) {
        logger.error('fetchCategories failed', { status: res.status, status_text: res.statusText }, requestID);
        return [];
      }
      const data: MinifluxCategory[] = await res.json();
      categories.value = data;
      logger.info('fetchCategories completed', { category_count: data.length }, requestID);
      return data;
    } catch (e) {
      logger.error('fetchCategories error', { error: String(e) }, requestID);
      return [];
    }
  }

  async function fetchCounters(): Promise<MinifluxCounters | null> {
    let requestID = '';
    try {
      const result = await fetchWithRequestId('/api/miniflux/counters');
      const res = result.response;
      requestID = result.requestID;
      if (!res.ok) {
        logger.error('fetchCounters failed', { status: res.status, status_text: res.statusText }, requestID);
        return null;
      }
      const data: MinifluxCounters = await res.json();
      counters.value = data;
      logger.info('fetchCounters completed', {
        unread_feed_count: Object.keys(data.unreads || {}).length,
        read_feed_count: Object.keys(data.reads || {}).length,
        remote_unread_total: Object.values(data.unreads || {}).reduce((sum, count) => sum + count, 0),
      }, requestID);
      return data;
    } catch (e) {
      logger.error('fetchCounters error', { error: String(e) }, requestID);
      return null;
    }
  }

  async function fetchEntries(filter: MinifluxArticleFilter = {}): Promise<MinifluxEntriesResponse | null> {
    isLoading.value = true;
    let requestID = '';
    try {
      const params = new URLSearchParams();
      if (filter.feed_id) params.append('feed_id', String(filter.feed_id));
      if (filter.category_id) params.append('category_id', String(filter.category_id));
      if (filter.status) params.append('status', filter.status);
      if (filter.starred) params.append('starred', 'true');
      if (filter.limit) params.append('limit', String(filter.limit));
      if (filter.offset) params.append('offset', String(filter.offset));
      if (filter.search) params.append('search', filter.search);

      const qs = params.toString();
      const url = `/api/miniflux/articles${qs ? '?' + qs : ''}`;
      const result = await fetchWithRequestId(url);
      const res = result.response;
      requestID = result.requestID;
      logger.info('fetchEntries started', { filter }, requestID);
      if (!res.ok) {
        logger.error('fetchEntries failed', { status: res.status, status_text: res.statusText, filter }, requestID);
        return null;
      }
      const data: MinifluxEntriesResponse = await res.json();
      entries.value = data.entries;
      totalEntries.value = data.total;
      logger.info('fetchEntries completed', {
        filter,
        entry_count: data.entries.length,
        total: data.total,
        read_count: data.entries.filter((entry) => entry.status === 'read').length,
        unread_count: data.entries.filter((entry) => entry.status === 'unread').length,
        removed_count: data.entries.filter((entry) => entry.status === 'removed').length,
      }, requestID);
      return data;
    } catch (e) {
      logger.error('fetchEntries error', { error: String(e), filter }, requestID);
      return null;
    } finally {
      isLoading.value = false;
    }
  }

  async function fetchEntry(id: number): Promise<MinifluxEntry | null> {
    let requestID = '';
    try {
      const result = await fetchWithRequestId(`/api/miniflux/articles/detail?id=${id}`);
      const res = result.response;
      requestID = result.requestID;
      if (!res.ok) {
        logger.error('fetchEntry failed', { entry_id: id, status: res.status, status_text: res.statusText }, requestID);
        return null;
      }
      const data = await res.json();
      logger.info('fetchEntry completed', { entry_id: id, remote_feed_id: data.feed_id }, requestID);
      return data;
    } catch (e) {
      logger.error('fetchEntry error', { entry_id: id, error: String(e) }, requestID);
      return null;
    }
  }

  async function updateStatus(entryIDs: number[], status: string, starred?: boolean): Promise<boolean> {
    let requestID = '';
    try {
      const result = await fetchWithRequestId('/api/miniflux/articles/status', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ entry_ids: entryIDs, status, starred }),
      });
      const res = result.response;
      requestID = result.requestID;
      if (!res.ok) {
        logger.error('updateStatus failed', {
          entry_ids: entryIDs,
          entry_count: entryIDs.length,
          status,
          starred,
          http_status: res.status,
          status_text: res.statusText,
        }, requestID);
      } else {
        logger.info('updateStatus completed', {
          entry_ids: entryIDs,
          entry_count: entryIDs.length,
          status,
          starred,
        }, requestID);
      }
      return res.ok;
    } catch (e) {
      logger.error('updateStatus error', { entry_ids: entryIDs, status, starred, error: String(e) }, requestID);
      return false;
    }
  }

  async function markFeedAsRead(feedID: number): Promise<boolean> {
    let requestID = '';
    try {
      const result = await fetchWithRequestId(`/api/miniflux/feeds/mark-read?id=${feedID}`, { method: 'POST' });
      const res = result.response;
      requestID = result.requestID;
      if (!res.ok) {
        logger.error('markFeedAsRead failed', { remote_feed_id: feedID, status: res.status, status_text: res.statusText }, requestID);
      } else {
        logger.info('markFeedAsRead completed', { remote_feed_id: feedID }, requestID);
      }
      return res.ok;
    } catch (e) {
      logger.error('markFeedAsRead error', { remote_feed_id: feedID, error: String(e) }, requestID);
      return false;
    }
  }

  async function markCategoryAsRead(categoryID: number): Promise<boolean> {
    let requestID = '';
    try {
      const result = await fetchWithRequestId(`/api/miniflux/categories/mark-read?id=${categoryID}`, { method: 'POST' });
      const res = result.response;
      requestID = result.requestID;
      if (!res.ok) {
        logger.error('markCategoryAsRead failed', { category_id: categoryID, status: res.status, status_text: res.statusText }, requestID);
      } else {
        logger.info('markCategoryAsRead completed', { category_id: categoryID }, requestID);
      }
      return res.ok;
    } catch (e) {
      logger.error('markCategoryAsRead error', { category_id: categoryID, error: String(e) }, requestID);
      return false;
    }
  }

  async function markAllAsRead(): Promise<boolean> {
    let requestID = '';
    try {
      const result = await fetchWithRequestId('/api/miniflux/mark-all-read', { method: 'POST' });
      const res = result.response;
      requestID = result.requestID;
      if (!res.ok) {
        logger.error('markAllAsRead failed', { status: res.status, status_text: res.statusText }, requestID);
      } else {
        logger.info('markAllAsRead completed', {}, requestID);
      }
      return res.ok;
    } catch (e) {
      logger.error('markAllAsRead error', { error: String(e) }, requestID);
      return false;
    }
  }

  async function toggleBookmark(entryID: number): Promise<boolean> {
    let requestID = '';
    try {
      const result = await fetchWithRequestId('/api/miniflux/articles/status', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ entry_ids: [entryID], starred: true }),
      });
      const res = result.response;
      requestID = result.requestID;
      if (!res.ok) {
        logger.error('toggleBookmark failed', { entry_id: entryID, status: res.status, status_text: res.statusText }, requestID);
      } else {
        logger.info('toggleBookmark completed', { entry_id: entryID }, requestID);
      }
      return res.ok;
    } catch (e) {
      logger.error('toggleBookmark error', { entry_id: entryID, error: String(e) }, requestID);
      return false;
    }
  }

  function reset() {
    feeds.value = [];
    categories.value = [];
    counters.value = { reads: {}, unreads: {} };
    entries.value = [];
    totalEntries.value = 0;
    isLoading.value = false;
  }

  return {
    feeds,
    categories,
    counters,
    entries,
    totalEntries,
    isLoading,
    isEnabled,
    fetchFeeds,
    fetchCategories,
    fetchCounters,
    fetchEntries,
    fetchEntry,
    updateStatus,
    markFeedAsRead,
    markCategoryAsRead,
    markAllAsRead,
    toggleBookmark,
    reset,
  };
});
