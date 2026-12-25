import { describe, expect, it } from 'vitest';

import { type CallNode, groupByContact, type HistoryItem, mergeHistory, searchPattern, toHistoryItem } from 'src/lib/call-history';

const employee = { role: 'TO' as const, handle: 'Anna Smith (101)', displayName: 'Anna Smith' };
const client = {
  role: 'FROM' as const,
  handle: '+77011112233',
  displayName: 'Old name',
  personId: 'p1',
  person: { name: { firstName: 'Bob', lastName: 'Lee' } },
};
const call = (changes: Partial<CallNode>, ...participants: object[]): CallNode => ({
  id: 'c1',
  direction: 'INBOUND',
  status: 'ANSWERED',
  startedAt: '2026-12-25T10:00:00Z',
  answeredAt: '2026-12-25T10:00:05Z',
  endedAt: '2026-12-25T10:01:10Z',
  callParticipants: { edges: participants.map((node) => ({ node })) } as CallNode['callParticipants'],
  ...changes,
});

const item = (id: string, number: string, changes: Partial<HistoryItem> = {}): HistoryItem => ({
  id, number, name: number, personId: null, isOutgoing: false, status: 'ANSWERED', startedAt: null, seconds: null, recordingUrl: null, ...changes,
});

describe('toHistoryItem', () => {
  it('shows the client, the length of the talk and the recording', () => {
    const callRecordings = { edges: [{ node: { audio: [null, { url: 'https://files/a.wav' }] } }] };
    expect(toHistoryItem(call({ callRecordings }, employee, client))).toEqual({
      id: 'c1', isOutgoing: false, status: 'ANSWERED', number: '+77011112233', name: 'Bob Lee', personId: 'p1',
      startedAt: '2026-12-25T10:00:00Z', seconds: 65, recordingUrl: 'https://files/a.wav',
    });
  });

  it('takes the callee of an outgoing call', () => {
    const outgoing = call({ direction: 'OUTBOUND', answeredAt: null }, { ...employee, role: 'FROM' }, { role: 'TO', handle: '103' });
    expect(toHistoryItem(outgoing)).toMatchObject({ isOutgoing: true, number: '103', name: '103', personId: null, seconds: null });
  });

  it('keeps a call with a hidden number', () => {
    expect(toHistoryItem(call({}, employee, { role: 'FROM', handle: null }))).toMatchObject({ number: '', name: '' });
    expect(toHistoryItem(call({}))).toMatchObject({ number: '', name: '' });
  });
});

describe('groupByContact', () => {
  it('has one row per number with its latest call and the contact of any of them', () => {
    const groups = groupByContact([item('1', '111'), item('2', '222'), item('3', '111', { name: 'Ann', personId: 'p' })]);
    expect(groups.map(({ count, last, name, personId }) => [count, last.id, name, personId])).toEqual([
      [2, '1', 'Ann', 'p'],
      [1, '2', '222', null],
    ]);
  });
});

describe('mergeHistory', () => {
  it('puts the refreshed calls on top and keeps the older ones', () => {
    const merged = mergeHistory([item('3', '3'), item('1', '1', { status: 'BUSY' })], [item('1', '1'), item('2', '2')]);
    expect(merged.map(({ id, status }) => [id, status])).toEqual([['3', 'ANSWERED'], ['1', 'BUSY'], ['2', 'ANSWERED']]);
  });
});

describe('searchPattern', () => {
  it('searches a number by its digits and a name as typed', () => {
    expect(searchPattern('+7 (701) 111-22')).toBe('%770111122%');
    expect(searchPattern('Ann 2')).toBe('%Ann 2%');
  });
});
