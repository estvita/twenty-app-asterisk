import { randomUUID } from 'crypto';
import { CoreApiClient } from 'twenty-client-sdk/core';
import { MetadataApiClient } from 'twenty-client-sdk/metadata';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import {
  AGENT_URL_KEY,
  CONTACT_CREATION_KEY,
  CONTEXTS_KEY,
  COUNTRY_KEY,
  EXTENSIONS_KEY,
  FOUND_CONTEXTS_KEY,
  RECORDINGS_KEY,
  SECRET_KEY,
  SYNC_REQUEST_KEY,
} from 'src/constants/settings';
import { APPLICATION_UNIVERSAL_IDENTIFIER } from 'src/constants/universal-identifiers';
import { sign } from 'src/lib/signature';
import { stableId } from 'src/lib/stable-id';

const core = new CoreApiClient();
// Twenty never returns a saved secret, so the tests cannot put it back: pass the current one to keep it.
const secret = process.env.ASTERISK_SECRET || randomUUID() + randomUUID();
const run = randomUUID().slice(0, 8);
const extension = `test-${run}`;
const KNOWN = '2025550181';
const NEW = '2025550182';
const UNKNOWN = '2025550183';

const sentIds: string[] = [];
const created: { mutation: string; id: string }[] = [];
const previousSettings: { key: string; value: string }[] = [];
let applicationId = '';
let memberId = '';
let memberHandle = '';
let personId = '';
let companyId = '';
let opportunityId = '';

const post = async (path: string, message: unknown, signedWith = secret) => {
  const body = JSON.stringify(message);
  const timestamp = String(Math.floor(Date.now() / 1000));
  const response = await fetch(`${process.env.TWENTY_API_URL}/s${path}`, {
    method: 'POST',
    headers: {
      'content-type': 'application/json',
      'x-asterisk-timestamp': timestamp,
      'x-asterisk-signature': sign(signedWith, timestamp, path, body),
    },
    body,
  });
  return { status: response.status, answer: await response.json() };
};

const send = async (changes: Record<string, unknown> = {}, signedWith = secret) => {
  const call = {
    id: `${run}.${sentIds.length}`,
    direction: 'INBOUND',
    status: 'ANSWERED',
    number: KNOWN,
    line: '12025550199',
    extension,
    context: 'trunk-us',
    started_at: '2026-12-25T10:00:00Z',
    answered_at: '2026-12-25T10:00:05Z',
    ended_at: '2026-12-25T10:01:00Z',
    ...changes,
  };
  sentIds.push(call.id);
  return { id: call.id, ...(await post('/asterisk/calls', call, signedWith)) };
};

const readCall = async (id: string) => {
  const { calls } = await core.query({
    calls: {
      __args: { filter: { externalId: { eq: id } } },
      edges: {
        node: {
          id: true, title: true, direction: true, status: true, startedAt: true, answeredAt: true, endedAt: true,
          callParticipants: {
            edges: { node: { role: true, handle: true, displayName: true, personId: true, workspaceMemberId: true } },
          },
          callTargets: { edges: { node: { targetPersonId: true, targetCompanyId: true, targetOpportunityId: true } } },
        },
      },
    },
  });
  // eslint-disable-next-line typescript/no-explicit-any
  return (calls?.edges ?? []).map(({ node }: any) => ({
    ...node,
    from: node.callParticipants.edges.map((edge: any) => edge.node).find(({ role }: any) => role === 'FROM'),
    to: node.callParticipants.edges.map((edge: any) => edge.node).find(({ role }: any) => role === 'TO'),
    participantCount: node.callParticipants.edges.length,
    targets: node.callTargets.edges
      .map((edge: any) => edge.node.targetPersonId ?? edge.node.targetCompanyId ?? edge.node.targetOpportunityId)
      .sort(),
  }));
};

const findPeople = async (number: string) => {
  const { people } = await core.query({
    people: { __args: { filter: { phones: { primaryPhoneNumber: { eq: number } } } }, edges: { node: { id: true } } },
  });
  return (people?.edges ?? []).map(({ node }: { node: { id: string } }) => node.id) as string[];
};

const create = async (object: 'Company' | 'Person' | 'Opportunity', data: Record<string, unknown>) => {
  const result = await core.mutation({ [`create${object}`]: { __args: { data }, id: true } });
  const { id } = result[`create${object}`] as { id: string };
  created.unshift({ mutation: `destroy${object}`, id });
  return id;
};

const saveSetting = (key: string, value: string) =>
  new MetadataApiClient().mutation({ updateOneApplicationVariable: { __args: { applicationId, key, value } } });

beforeAll(async () => {
  for (const number of [KNOWN, NEW, UNKNOWN]) {
    if ((await findPeople(number)).length > 0) throw new Error(`The workspace already has a person with ${number}`);
  }
  const { workspaceMembers } = await core.query({ workspaceMembers: { __args: { first: 1 }, edges: { node: { id: true, name: { firstName: true, lastName: true } } } } });
  const member = workspaceMembers?.edges[0].node;
  memberId = member?.id as string;
  memberHandle = `${member?.name?.firstName} ${member?.name?.lastName} (${extension})`;

  const metadata = new MetadataApiClient();
  const { findOneApplication } = await metadata.query({
    findOneApplication: {
      __args: { universalIdentifier: APPLICATION_UNIVERSAL_IDENTIFIER },
      id: true,
      applicationVariables: { key: true, value: true },
    },
  });
  applicationId = findOneApplication?.id as string;
  for (const { key, value } of findOneApplication?.applicationVariables ?? []) {
    if (key !== SECRET_KEY) previousSettings.push({ key, value: value ?? '' });
  }
  await saveSetting(SECRET_KEY, secret);
  await saveSetting(CONTACT_CREATION_KEY, 'OUTGOING');
  await saveSetting(COUNTRY_KEY, 'KZ');
  await saveSetting(RECORDINGS_KEY, 'true');
  await saveSetting(CONTEXTS_KEY, JSON.stringify({ 'trunk-us': { kind: 'external', country: 'US' } }));
  await saveSetting(EXTENSIONS_KEY, JSON.stringify({ [memberId]: ['100', extension] }));

  companyId = await create('Company', { name: `Asterisk test ${run}` });
  personId = await create('Person', {
    name: { firstName: 'Asterisk', lastName: `Test ${run}` },
    companyId,
    phones: { primaryPhoneNumber: KNOWN, primaryPhoneCallingCode: '+1', primaryPhoneCountryCode: 'US' },
  });
  opportunityId = await create('Opportunity', { name: `Asterisk test ${run}`, pointOfContactId: personId });
});

afterAll(async () => {
  for (const { key, value } of previousSettings) await saveSetting(key, value);
  for (const id of new Set(sentIds)) {
    await core.mutation({
      destroyCallRecordings: { __args: { filter: { id: { eq: stableId(`recording:${id}`) } } }, id: true },
    });
    await core.mutation({ destroyCalls: { __args: { filter: { id: { eq: stableId(`call:${id}`) } } }, id: true } });
  }
  created.unshift(...(await findPeople(NEW)).map((id) => ({ mutation: 'destroyPerson', id })));
  for (const { mutation, id } of created) await core.mutation({ [mutation]: { __args: { id }, id: true } });
});

describe('a call from the agent', () => {
  it('is saved with the person, the member and everything the person belongs to', async () => {
    const { id, status, answer } = await send();
    expect({ status, answer }).toEqual({ status: 200, answer: { id } });
    const [call, ...others] = await readCall(id);
    expect(others).toEqual([]);
    expect(call).toMatchObject({
      title: `Call from Asterisk Test ${run} to +12025550199`,
      direction: 'INBOUND',
      status: 'ANSWERED',
      startedAt: '2026-12-25T10:00:00.000Z',
      answeredAt: '2026-12-25T10:00:05.000Z',
      endedAt: '2026-12-25T10:01:00.000Z',
      from: { handle: `+1${KNOWN}`, personId, workspaceMemberId: null },
      to: { handle: memberHandle, personId: null, workspaceMemberId: memberId },
      participantCount: 2,
      targets: [personId, companyId, opportunityId].sort(),
    });
  });

  it('is saved once when it is sent again or twice at once', async () => {
    const { id } = await send();
    await send({ id });
    const both = await Promise.all([send({ id: `${run}.twice` }), send({ id: `${run}.twice` })]);
    expect(both.map(({ status }) => status)).toEqual([200, 200]);
    for (const externalId of [id, `${run}.twice`]) {
      const calls = await readCall(externalId);
      expect(calls).toHaveLength(1);
      expect(calls[0]).toMatchObject({ participantCount: 2, targets: { length: 3 } });
    }
  });

  it('creates one contact for a new number only when the call is outgoing', async () => {
    const incoming = await send({ number: UNKNOWN, status: 'NO_ANSWER', answered_at: undefined, extension: '999' });
    expect(await findPeople(UNKNOWN)).toEqual([]);
    expect((await readCall(incoming.id))[0]).toMatchObject({
      title: `Call from +1${UNKNOWN} to +12025550199`,
      answeredAt: null,
      from: { handle: `+1${UNKNOWN}`, personId: null },
      to: { handle: '999', displayName: 'Extension 999', workspaceMemberId: null },
      targets: [],
    });

    const outgoing = { direction: 'OUTBOUND', number: NEW, line: undefined };
    const calls = await Promise.all([send({ ...outgoing, id: `${run}.a` }), send({ ...outgoing, id: `${run}.b` })]);
    const people = await findPeople(NEW);
    expect(people).toHaveLength(1);
    for (const { id } of calls) {
      expect((await readCall(id))[0]).toMatchObject({
        title: `Call to +1${NEW}`,
        from: { handle: memberHandle, workspaceMemberId: memberId },
        to: { handle: `+1${NEW}`, personId: people[0] },
        targets: people,
      });
    }
  });

  it('is saved without a number when the caller hid it', async () => {
    const { id } = await send({ number: '' });
    expect((await readCall(id))[0]).toMatchObject({ title: 'Call from a hidden number to +12025550199', from: { handle: '' }, targets: [] });
  });

  it('stays deleted in Twenty', async () => {
    const { id } = await send();
    const [call] = await readCall(id);
    await core.mutation({ deleteCall: { __args: { id: call.id }, id: true } });
    expect((await send({ id })).status).toBe(200);
    expect(await readCall(id)).toEqual([]);
  });

  it('is refused without the secret or with bad data', async () => {
    const stranger = await send({}, 'another secret');
    expect(stranger.status).toBe(401);
    expect(await readCall(stranger.id)).toEqual([]);
    expect((await send({ direction: 'INTERNAL' })).status).toBe(400);
  });
});

// One second of silence, 8 kHz and 16 bits, as Asterisk writes it.
const silence = () => {
  const wav = Buffer.alloc(44 + 16_000);
  wav.write('RIFF', 0);
  wav.writeUInt32LE(wav.length - 8, 4);
  wav.write('WAVEfmt ', 8);
  wav.writeUInt32LE(16, 16);
  wav.writeUInt16LE(1, 20);
  wav.writeUInt16LE(1, 22);
  wav.writeUInt32LE(8_000, 24);
  wav.writeUInt32LE(16_000, 28);
  wav.writeUInt16LE(2, 32);
  wav.writeUInt16LE(16, 34);
  wav.write('data', 36);
  wav.writeUInt32LE(16_000, 40);
  return wav;
};

const readRecordings = async (callId: string) => {
  const { callRecordings } = await core.query({
    callRecordings: {
      __args: { filter: { callId: { eq: stableId(`call:${callId}`) } } },
      edges: {
        node: { id: true, title: true, status: true, startedAt: true, endedAt: true, audio: { label: true, url: true } },
      },
    },
  });
  // eslint-disable-next-line typescript/no-explicit-any
  return (callRecordings?.edges ?? []).map(({ node }: any) => node);
};

describe('a recording from the agent', () => {
  const wav = silence();
  const report = (callId: string) => ({ call_id: callId, name: `${callId}.wav`, size: wav.length });
  const nothingToDo = (callId: string) => ({ status: 200, answer: { id: callId, upload: null } });

  it('is uploaded and attached to its call once', async () => {
    const { id } = await send();
    const { answer } = await post('/asterisk/recordings', report(id));
    const uploaded = await fetch(answer.upload.url, {
      method: 'PUT',
      headers: { 'content-type': answer.upload.content_type },
      body: wav,
    });
    expect(uploaded.ok).toBe(true);
    const uploadedReport = { ...report(id), file_id: answer.upload.file_id };
    expect(await post('/asterisk/recordings', uploadedReport)).toEqual(nothingToDo(id));
    // When the answer is lost, the agent starts again.
    expect(await post('/asterisk/recordings', report(id))).toEqual(nothingToDo(id));
    expect(await post('/asterisk/recordings', uploadedReport)).toEqual(nothingToDo(id));

    const recordings = await readRecordings(id);
    expect(recordings).toHaveLength(1);
    expect(recordings[0]).toMatchObject({
      title: `Call from Asterisk Test ${run} to +12025550199`,
      status: 'COMPLETED',
      startedAt: '2026-12-25T10:00:05.000Z',
      endedAt: '2026-12-25T10:01:00.000Z',
      audio: [{ label: `${id}.wav` }],
    });
    const played = await fetch(recordings[0].audio[0].url);
    expect(played.headers.get('content-type')).toMatch(/^audio\//);
    expect(Buffer.from(await played.arrayBuffer()).equals(wav)).toBe(true);
  });

  it('is not needed for a deleted, missed or unknown call or when recordings are off', async () => {
    const deleted = await send();
    await core.mutation({ deleteCall: { __args: { id: stableId(`call:${deleted.id}`) }, id: true } });
    const missed = await send({ status: 'NO_ANSWER', answered_at: undefined });
    for (const id of [deleted.id, missed.id, `${run}.unknown`]) {
      expect(await post('/asterisk/recordings', report(id))).toEqual(nothingToDo(id));
    }
    const { id } = await send();
    await saveSetting(RECORDINGS_KEY, 'false');
    expect(await post('/asterisk/recordings', report(id))).toEqual(nothingToDo(id));
    await saveSetting(RECORDINGS_KEY, 'true');
  });
});

it('creates no contacts when the settings say so', async () => {
  const metadata = new MetadataApiClient();
  const { findOneApplication } = await metadata.query({
    findOneApplication: {
      __args: { universalIdentifier: APPLICATION_UNIVERSAL_IDENTIFIER },
      applicationVariables: { key: true, value: true },
    },
  });
  const variables = findOneApplication?.applicationVariables ?? [];
  expect(variables.find(({ key }: { key: string }) => key === SECRET_KEY)?.value).not.toContain(secret);
  await saveSetting(CONTACT_CREATION_KEY, 'NEVER');
  await send({ direction: 'OUTBOUND', number: UNKNOWN });
  expect(await findPeople(UNKNOWN)).toEqual([]);
});

it('exchanges the contexts with the agent', async () => {
  await saveSetting(SYNC_REQUEST_KEY, run);
  const contexts = ['from-internal', 'trunk-us', 'door'].map((name) => ({ name, endpoints: ['100'], total: 1 }));
  const kinds = { 'from-internal': 'internal', 'trunk-us': 'external' };
  expect(await post('/asterisk/contexts', { found: { contexts, request: run } })).toEqual({
    status: 200,
    answer: { contexts: kinds, request: run },
  });
  // A later check without news gets the kinds of the saved contexts.
  expect((await post('/asterisk/contexts', {})).answer).toEqual({ contexts: kinds, request: run });
  const { findOneApplication } = await new MetadataApiClient().query({
    findOneApplication: {
      __args: { universalIdentifier: APPLICATION_UNIVERSAL_IDENTIFIER },
      applicationVariables: { key: true, value: true },
    },
  });
  const found = findOneApplication?.applicationVariables?.find(({ key }: { key: string }) => key === FOUND_CONTEXTS_KEY);
  expect(JSON.parse(found?.value ?? '')).toMatchObject({ contexts, request: run });
});

it('lets only members call and reports an agent that does not answer', async () => {
  const ask = async (path: string, authorization?: string) => {
    const response = await fetch(`${process.env.TWENTY_API_URL}/s${path}`, {
      method: 'POST',
      headers: { 'content-type': 'application/json', ...(authorization ? { authorization } : {}) },
      body: JSON.stringify({ to: `+1${KNOWN}` }),
    });
    return { status: response.status, answer: await response.json() };
  };
  const apiKey = `Bearer ${process.env.TWENTY_API_KEY}`;
  await saveSetting(AGENT_URL_KEY, 'http://127.0.0.1:9');
  for (const path of ['/asterisk/dial', '/asterisk/check']) {
    expect((await ask(path)).status).toBeGreaterThanOrEqual(400);
  }
  expect((await ask('/asterisk/check', apiKey)).answer).toEqual({ problem: 'UNREACHABLE' });
  // The key of the test may belong to the member whose extension is set above.
  await saveSetting(EXTENSIONS_KEY, '{}');
  expect((await ask('/asterisk/dial', apiKey)).answer).toEqual({ problem: 'NO_EXTENSION' });
});
