import { describe, expect, it } from 'vitest';

import { type FoundContexts, InvalidContextsError, kindsByName, parseContextsReport } from 'src/lib/contexts';

const found = (...names: string[]): FoundContexts => ({
  contexts: names.map((name) => ({ name, endpoints: ['100'], total: 1 })),
  at: '2026-12-25T10:00:00.000Z',
});

describe('kindsByName', () => {
  it('knows the usual contexts of FreePBX and leaves out the others', () => {
    expect(kindsByName({}, found('from-internal', 'from-pstn', 'from-trunk-de', 'door', 'constructor'))).toEqual({
      'from-internal': 'internal',
      'from-pstn': 'external',
      'from-trunk-de': 'external',
    });
  });

  it('prefers what the administrator chose, also for a context that was not found', () => {
    const choices = { 'from-internal': { kind: 'exclude' }, gate: { kind: 'internal' } } as const;
    expect(kindsByName(choices, found('from-internal'))).toEqual({ 'from-internal': 'exclude', gate: 'internal' });
    expect(kindsByName(choices, undefined)).toEqual({ 'from-internal': 'exclude', gate: 'internal' });
  });
});

describe('parseContextsReport', () => {
  const now = new Date('2026-12-25T10:00:00Z');

  it('reads the list and the problem', () => {
    const contexts = [{ name: 'from-internal', endpoints: ['100', '101'], total: 7 }];
    expect(parseContextsReport(JSON.stringify({ found: { contexts, request: 'r1' } }), now)).toEqual({
      contexts,
      problem: undefined,
      request: 'r1',
      at: now.toISOString(),
    });
    expect(parseContextsReport('{"found":{"contexts":[],"problem":"FORBIDDEN"}}', now)?.problem).toBe('FORBIDDEN');
  });

  it('returns nothing for a check without news', () => {
    expect(parseContextsReport('{}')).toBeUndefined();
  });

  it('refuses anything else', () => {
    for (const body of ['', '[', 'null', '{"found":{}}', '{"found":{"contexts":[{}]}}', '{"found":{"contexts":["a"]}}']) {
      expect(() => parseContextsReport(body)).toThrow(InvalidContextsError);
    }
  });
});
