import type { Feed, MinifluxEntriesResponse } from '@/types/models';

function isInCategory(feed: Feed, category: string): boolean {
  if (category === '') {
    return !feed.category;
  }

  return feed.category === category || feed.category.startsWith(`${category}/`);
}

export function getExclusiveMinifluxFeedIDs(feeds: Feed[], category: string): number[] {
  const categoryFeeds = feeds.filter((feed) => isInCategory(feed, category));
  if (
    categoryFeeds.length === 0 ||
    categoryFeeds.some((feed) => !feed.is_miniflux_source || !feed.miniflux_feed_id)
  ) {
    return [];
  }

  return categoryFeeds.map((feed) => feed.miniflux_feed_id!);
}

export function paginateMinifluxEntries(
  responses: MinifluxEntriesResponse[],
  page: number,
  pageSize: number
): MinifluxEntriesResponse {
  const entries = responses
    .flatMap((response) => response.entries)
    .sort((a, b) => Date.parse(b.published_at) - Date.parse(a.published_at));
  const offset = (page - 1) * pageSize;

  return {
    total: responses.reduce((total, response) => total + response.total, 0),
    entries: entries.slice(offset, offset + pageSize),
  };
}
