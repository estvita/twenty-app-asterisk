import { CoreApiClient } from 'twenty-client-sdk/core';

import { CALL_FIELDS, type CallNode, type HistoryItem, searchPattern, toHistoryItem } from 'src/lib/call-history';

export type CallsPage = { items: HistoryItem[]; nextCursor: string | null };

type Connection<T> = {
  edges: { node: T }[];
  pageInfo: { hasNextPage?: boolean | null; endCursor?: string | null };
};

const CALLS_PER_PAGE = 20;
const PAGE_INFO = { hasNextPage: true, endCursor: true };

const toPage = <T>(connection: Connection<T> | null | undefined, callOf: (node: T) => CallNode | null | undefined): CallsPage => {
  if (!connection) throw new Error('Twenty returned no calls');
  const { edges, pageInfo } = connection;
  // A search finds the same call by both of its participants.
  const calls = new Map(edges.flatMap(({ node }) => callOf(node) ?? []).map((call) => [call.id, call]));
  return {
    // Calls of a person come in the order in which they were saved.
    items: [...calls.values()].map(toHistoryItem).sort((a, b) => (b.startedAt ?? '').localeCompare(a.startedAt ?? '')),
    nextCursor: pageInfo.hasNextPage ? (pageInfo.endCursor ?? null) : null,
  };
};

// The latest calls: of a person or of everybody, all or with a number or a name.
export const loadCalls = async ({
  personId,
  search,
  after,
}: {
  personId: string | null;
  search: string;
  after?: string;
}): Promise<CallsPage> => {
  const client = new CoreApiClient();
  const page = { first: CALLS_PER_PAGE, ...(after ? { after } : {}) };
  type WithCall = { call?: CallNode | null };

  if (search) {
    const pattern = searchPattern(search);
    const matches = { or: [{ handle: { ilike: pattern } }, { displayName: { ilike: pattern } }] };
    const { callParticipants } = await client.query({
      callParticipants: {
        __args: {
          ...page,
          filter: personId ? { and: [{ personId: { eq: personId } }, matches] } : matches,
          orderBy: [{ createdAt: 'DescNullsLast' }],
        },
        edges: { node: { call: CALL_FIELDS } },
        pageInfo: PAGE_INFO,
      },
    });
    return toPage(callParticipants as Connection<WithCall>, ({ call }) => call);
  }
  if (personId) {
    const { callTargets } = await client.query({
      callTargets: {
        __args: { ...page, filter: { targetPersonId: { eq: personId } }, orderBy: [{ createdAt: 'DescNullsLast' }] },
        edges: { node: { call: CALL_FIELDS } },
        pageInfo: PAGE_INFO,
      },
    });
    return toPage(callTargets as Connection<WithCall>, ({ call }) => call);
  }
  const { calls } = await client.query({
    calls: {
      __args: { ...page, orderBy: [{ startedAt: 'DescNullsLast' }] },
      edges: { node: CALL_FIELDS },
      pageInfo: PAGE_INFO,
    },
  });
  return toPage(calls as Connection<CallNode>, (call) => call);
};

type PersonPhone = { number?: string | null; callingCode?: string | null };

// All numbers of a person, the main one first.
export const loadPhones = async (personId: string): Promise<string[]> => {
  const { person } = await new CoreApiClient().query({
    person: {
      __args: { filter: { id: { eq: personId } } },
      phones: {
        primaryPhoneNumber: true,
        primaryPhoneCallingCode: true,
        additionalPhones: { number: true, callingCode: true },
      },
    },
  });
  const phones: PersonPhone[] = [
    { number: person?.phones?.primaryPhoneNumber, callingCode: person?.phones?.primaryPhoneCallingCode },
    ...(person?.phones?.additionalPhones ?? []),
  ];
  return phones.flatMap(({ number, callingCode }) => (number ? [`${callingCode ?? ''}${number}`] : []));
};
