import { describe, expect, it } from 'vitest';

import { InvalidReportError, parseCallReport } from 'src/lib/call-report';

const report = {
  id: '1700000000.1',
  direction: 'INBOUND',
  status: 'ANSWERED',
  number: '87011234567',
  line: '77172000000',
  extension: '101',
  context: 'from-pstn',
  started_at: '2026-12-25T10:00:00+05:00',
  answered_at: '2026-12-25T10:00:05+05:00',
  ended_at: '2026-12-25T10:01:00.5+05:00',
};
const parse = (changes: Record<string, unknown> = {}) => parseCallReport(JSON.stringify({ ...report, ...changes }));

describe('parseCallReport', () => {
  it('reads a call of the agent', () => {
    expect(parse()).toEqual({
      id: '1700000000.1',
      direction: 'INBOUND',
      status: 'ANSWERED',
      number: '87011234567',
      line: '77172000000',
      extension: '101',
      context: 'from-pstn',
      startedAt: '2026-12-25T05:00:00.000Z',
      answeredAt: '2026-12-25T05:00:05.000Z',
      endedAt: '2026-12-25T05:01:00.500Z',
    });
  });

  it('reads a missed call of a hidden number', () => {
    const missed = { number: '', status: 'NO_ANSWER', line: undefined, extension: undefined, context: undefined, answered_at: undefined };
    expect(parse(missed)).toMatchObject({ number: '', extension: undefined, answeredAt: undefined });
  });

  it.each([
    [{ id: '' }, 'id is missing'],
    [{ id: 5 }, 'id is not a string'],
    [{ direction: 'INTERNAL' }, 'direction is not one of'],
    [{ status: undefined }, 'status is not one of'],
    [{ started_at: 'yesterday' }, 'started_at is not a time'],
    [{ ended_at: undefined }, 'ended_at is missing'],
  ])('refuses %o', (changes, message) => {
    expect(() => parse(changes)).toThrow(message);
    expect(() => parse(changes)).toThrow(InvalidReportError);
  });

  it.each(['', 'text', 'null', '5'])('refuses the body %o', (body) => {
    expect(() => parseCallReport(body)).toThrow(InvalidReportError);
  });
});
