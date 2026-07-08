import { describe, expect, it } from 'vitest';
import { createRequestId, redactFields } from './logger';

describe('logger utilities', () => {
  it('redacts sensitive fields', () => {
    const result = redactFields({
      api_key: 'secret',
      authorization: 'Bearer token',
      article_count: 3,
      content: 'body',
    });

    expect(result.api_key).toBe('[REDACTED]');
    expect(result.authorization).toBe('[REDACTED]');
    expect(result.content).toBe('[REDACTED]');
    expect(result.article_count).toBe(3);
  });

  it('generates frontend request ids', () => {
    expect(createRequestId()).toMatch(/^web-/);
  });
});

