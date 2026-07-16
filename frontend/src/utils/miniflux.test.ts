import { describe, expect, it } from 'vitest';
import type { Feed, MinifluxEntriesResponse } from '@/types/models';
import { getExclusiveMinifluxFeedIDs, paginateMinifluxEntries } from './miniflux';

function feed(id: number, category: string, isMinifluxSource: boolean, minifluxFeedID?: number): Feed {
  return {
    id,
    title: `Feed ${id}`,
    url: `https://example.com/${id}.xml`,
    category,
    last_fetched_at: '',
    is_miniflux_source: isMinifluxSource,
    miniflux_feed_id: minifluxFeedID,
  };
}

describe('Miniflux category helpers', () => {
  it('returns remote feed IDs for an exclusively Miniflux category', () => {
    const ids = getExclusiveMinifluxFeedIDs(
      [feed(1, 'News', true, 101), feed(2, 'News/Tech', true, 102)],
      'News'
    );

    expect(ids).toEqual([101, 102]);
  });

  it('keeps mixed-source categories on the local article path', () => {
    const ids = getExclusiveMinifluxFeedIDs(
      [feed(1, 'News', true, 101), feed(2, 'News', false)],
      'News'
    );

    expect(ids).toEqual([]);
  });

  it('keeps a category on the local path until every Miniflux feed has a remote ID', () => {
    const ids = getExclusiveMinifluxFeedIDs([feed(1, 'News', true)], 'News');

    expect(ids).toEqual([]);
  });

  it('sorts and paginates entries returned for multiple feeds', () => {
    const result = paginateMinifluxEntries(
      [
        {
          total: 2,
          entries: [
            { id: 1, feed_id: 101, title: 'Older', url: '', published_at: '2026-01-01T00:00:00Z', created_at: '', status: 'unread', starred: false },
            { id: 2, feed_id: 101, title: 'Newest', url: '', published_at: '2026-01-03T00:00:00Z', created_at: '', status: 'unread', starred: false },
          ],
        },
        {
          total: 1,
          entries: [
            { id: 3, feed_id: 102, title: 'Middle', url: '', published_at: '2026-01-02T00:00:00Z', created_at: '', status: 'read', starred: false },
          ],
        },
      ] satisfies MinifluxEntriesResponse[],
      2,
      2
    );

    expect(result.total).toBe(3);
    expect(result.entries.map((entry) => entry.id)).toEqual([1]);
  });
});
