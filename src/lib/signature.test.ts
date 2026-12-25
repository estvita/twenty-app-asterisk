import { describe, expect, it } from 'vitest';

import { findSignatureProblem, sign } from 'src/lib/signature';

const secret = '0123456789abcdef0123456789abcdef';
const timestamp = '1700000000';
const path = '/asterisk/calls';
const body = '{"id":"1.1"}';

const check = (changes: Partial<Parameters<typeof findSignatureProblem>[0]> = {}) =>
  findSignatureProblem({
    secret,
    path,
    body,
    headers: { 'x-asterisk-timestamp': timestamp, 'x-asterisk-signature': sign(secret, timestamp, path, body) },
    nowSeconds: 1700000000,
    ...changes,
  });

describe('signature', () => {
  // The same example is in agent/internal/twenty/twenty_test.go.
  it('equals the signature of the agent', () => {
    expect(sign(secret, timestamp, path, body)).toBe(
      'sha256=8c14ecc2a5c3828802986f7d8ee357774cd5ee8af5d0dab54f005399fed6ecc5',
    );
  });

  it('accepts a request of the agent', () => {
    expect(check()).toBeUndefined();
    expect(check({ nowSeconds: 1700000300 })).toBeUndefined();
  });

  it('refuses anything else', () => {
    expect(check({ secret: `${secret}0` })).toContain('wrong signature');
    expect(check({ body: '{"id":"1.2"}' })).toContain('wrong signature');
    expect(check({ path: '/asterisk/other' })).toContain('wrong signature');
    expect(check({ headers: {} })).toContain('wrong signature');
    expect(check({ nowSeconds: 1700000301 })).toBe("the agent's clock is 301 seconds off");
    expect(check({ nowSeconds: 1699999699 })).toContain('seconds off');
    const headers = { 'x-asterisk-timestamp': 'now', 'x-asterisk-signature': sign(secret, 'now', path, body) };
    expect(check({ headers })).toContain('seconds off');
  });
});
