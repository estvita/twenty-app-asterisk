import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { sign } from 'src/lib/signature';
import { dial } from 'src/logic-functions/dial';

const secret = '0123456789abcdef0123456789abcdef';
const agent = vi.fn();

const call = (to: unknown = '+77012345678', workspaceMemberId: string | null = 'm1') =>
  dial({ body: { to } as { to: string } }, { workspaceMemberId });
const answer = (status: number, body: string) => agent.mockResolvedValue(new Response(body, { status }));

describe('dial', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', agent);
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    vi.stubEnv('ASTERISK_SECRET', secret);
    vi.stubEnv('AGENT_URL', 'https://pbx.example.com:8443');
    vi.stubEnv('EXTENSIONS', JSON.stringify({ m1: ['101', '102'], m2: [] }));
    answer(200, '{"ok":true}');
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.unstubAllEnvs();
    vi.resetAllMocks();
  });

  it('asks the agent to call from the main extension of the member', async () => {
    expect(await call()).toEqual({});
    const [url, { body, headers }] = agent.mock.calls[0];
    expect(url).toBe('https://pbx.example.com:8443/dial');
    expect(JSON.parse(body)).toEqual({ extension: '101', number: '+77012345678' });
    expect(headers['x-asterisk-signature']).toBe(sign(secret, headers['x-asterisk-timestamp'], '/dial', body));
  });

  it('dials the number the way the PBX expects it', async () => {
    vi.stubEnv('COUNTRY', 'KZ');
    vi.stubEnv('DIAL_FORMAT', 'LOCAL');
    await call();
    expect(JSON.parse(agent.mock.calls[0][1].body).number).toBe('87012345678');
  });

  it('does not ask without a phone, a number or an address', async () => {
    expect(await call('+77012345678', 'm2')).toEqual({ problem: 'NO_EXTENSION' });
    expect(await call('+77012345678', 'm3')).toEqual({ problem: 'NO_EXTENSION' });
    expect(await call('+77012345678', null)).toEqual({ problem: 'NO_EXTENSION' });
    expect(await call('Anna')).toEqual({ problem: 'WRONG_NUMBER' });
    expect(await call(null)).toEqual({ problem: 'WRONG_NUMBER' });
    vi.stubEnv('AGENT_URL', '');
    expect(await call()).toEqual({ problem: 'NOT_SET_UP' });
    expect(agent).not.toHaveBeenCalled();
  });

  it('tells what the agent says', async () => {
    answer(200, '{"ok":false,"problem":"UNAVAILABLE"}');
    expect(await call()).toEqual({ problem: 'UNAVAILABLE' });
    answer(401, 'refused');
    expect(await call()).toEqual({ problem: 'REFUSED' });
    for (const [status, body] of [[200, '<html></html>'], [200, '{}'], [502, 'Bad gateway'], [404, '{}']] as const) {
      answer(status, body);
      expect(await call()).toEqual({ problem: 'UNREACHABLE' });
    }
    agent.mockRejectedValue(new TypeError('fetch failed'));
    expect(await call()).toEqual({ problem: 'UNREACHABLE' });
  });
});
