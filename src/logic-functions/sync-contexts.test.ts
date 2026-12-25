import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { saveVariable } from 'src/lib/settings-api';
import { sign } from 'src/lib/signature';
import { syncContexts } from 'src/logic-functions/sync-contexts';

vi.mock('src/lib/settings-api', () => ({ saveVariable: vi.fn() }));

const secret = '0123456789abcdef0123456789abcdef';

const send = async (body: string, path = '/asterisk/contexts') => {
  const timestamp = String(Math.floor(Date.now() / 1000));
  const headers = {
    'x-asterisk-timestamp': timestamp,
    'x-asterisk-signature': sign(secret, timestamp, path, body),
  };
  return (await syncContexts({ headers, rawBody: body })) as { status?: number };
};

describe('syncContexts', () => {
  beforeEach(() => vi.stubEnv('ASTERISK_SECRET', secret));
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.mocked(saveVariable).mockReset();
  });

  it('saves the found contexts and answers with their kinds', async () => {
    vi.stubEnv('CONTEXTS', '{"door":{"kind":"exclude"}}');
    vi.stubEnv('SYNC_REQUEST', 'r2');
    const contexts = ['from-internal', 'door', 'other'].map((name) => ({ name, endpoints: ['1'], total: 1 }));
    expect(await send(JSON.stringify({ found: { contexts, request: 'r1' } }))).toEqual({
      contexts: { 'from-internal': 'internal', door: 'exclude' },
      request: 'r2',
    });
    const [key, value] = vi.mocked(saveVariable).mock.calls[0];
    expect(key).toBe('FOUND_CONTEXTS');
    expect(JSON.parse(value)).toMatchObject({ contexts, request: 'r1' });
  });

  it('saves nothing when the agent has no news', async () => {
    vi.stubEnv('FOUND_CONTEXTS', '{"contexts":[{"name":"from-pstn","endpoints":[],"total":0}],"at":""}');
    expect(await send('{}')).toEqual({ contexts: { 'from-pstn': 'external' }, request: '' });
    expect(saveVariable).not.toHaveBeenCalled();
  });

  it('refuses strangers, bad data and a signature made for another route', async () => {
    expect((await send('{}', '/asterisk/calls')).status).toBe(401);
    expect((await send('{"found":1}')).status).toBe(400);
    vi.stubEnv('ASTERISK_SECRET', '');
    expect((await send('{}')).status).toBe(403);
    expect(saveVariable).not.toHaveBeenCalled();
  });
});
