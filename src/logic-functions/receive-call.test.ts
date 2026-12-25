import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { logCall } from 'src/lib/call-log';
import { sign } from 'src/lib/signature';
import { receiveCall } from 'src/logic-functions/receive-call';

vi.mock('src/lib/call-log', () => ({ logCall: vi.fn() }));

const secret = '0123456789abcdef0123456789abcdef';
const call = {
  id: '1.1',
  direction: 'INBOUND',
  status: 'NO_ANSWER',
  number: '',
  started_at: '2026-12-25T10:00:00Z',
  ended_at: '2026-12-25T10:00:09Z',
};

const send = async (body: string, signedWith = secret) => {
  const timestamp = String(Math.floor(Date.now() / 1000));
  const headers = {
    'x-asterisk-timestamp': timestamp,
    'x-asterisk-signature': sign(signedWith, timestamp, '/asterisk/calls', body),
  };
  return (await receiveCall({ headers, rawBody: body })) as { id?: string; status?: number };
};

describe('receiveCall', () => {
  beforeEach(() => vi.stubEnv('ASTERISK_SECRET', secret));
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.mocked(logCall).mockReset();
  });

  it('saves a signed call and answers with its id', async () => {
    expect(await send(JSON.stringify(call))).toEqual({ id: '1.1' });
    expect(logCall).toHaveBeenCalledOnce();
  });

  it('applies the country of the context, the general one and the voicemail setting', async () => {
    vi.stubEnv('COUNTRY', 'KZ');
    vi.stubEnv('CONTEXTS', '{"trunk-de":{"kind":"external","country":"DE"},"from-pstn":{"kind":"external"}}');
    for (const context of ['trunk-de', 'from-pstn', undefined]) {
      await send(JSON.stringify({ ...call, status: 'VOICEMAIL', context }));
    }
    expect(vi.mocked(logCall).mock.calls.map(([report]) => report.country)).toEqual(['DE', 'KZ', 'KZ']);
    expect(logCall).toHaveBeenLastCalledWith(expect.objectContaining({ status: 'VOICEMAIL' }));
    vi.stubEnv('VOICEMAIL', 'false');
    await send(JSON.stringify({ ...call, status: 'VOICEMAIL' }));
    expect(logCall).toHaveBeenLastCalledWith(expect.objectContaining({ status: 'NO_ANSWER' }));
  });

  it('saves nothing without a good secret and signature', async () => {
    expect((await send(JSON.stringify(call), 'another secret')).status).toBe(401);
    vi.stubEnv('ASTERISK_SECRET', 'short');
    expect((await send(JSON.stringify(call), 'short')).status).toBe(403);
    vi.stubEnv('ASTERISK_SECRET', '');
    expect((await send(JSON.stringify(call), '')).status).toBe(403);
    expect(logCall).not.toHaveBeenCalled();
  });

  it('answers 400 only to a call that can never be saved', async () => {
    expect((await send('{}')).status).toBe(400);
    vi.mocked(logCall).mockRejectedValue(new Error('Twenty is busy'));
    await expect(send(JSON.stringify(call))).rejects.toThrow('Twenty is busy');
  });
});
