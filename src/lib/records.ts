import { CoreApiClient } from 'twenty-client-sdk/core';

type Edges<T> = { edges: { node: T }[] } | null | undefined;
type NewRecord = { id: string } & Record<string, unknown>;

const CREATE = {
  calls: 'createCalls',
  callParticipants: 'createCallParticipants',
  callTargets: 'createCallTargets',
  callRecordings: 'createCallRecordings',
} as const;

type Collection = keyof typeof CREATE;

export const client = () => new CoreApiClient({ runAs: 'application' });

export const nodesOf = <T>(connection: Edges<T>, name: string) => {
  if (!connection) throw new Error(`Twenty returned no ${name}`);
  return connection.edges.map(({ node }) => node);
};

// Records deleted in Twenty count as saved: a call sent again must not bring them back.
const WITH_DELETED = { or: [{ deletedAt: { is: 'NULL' } }, { deletedAt: { is: 'NOT_NULL' } }] };

export const findSaved = async (collection: Collection, ids: string[]) => {
  const result = await client().query({
    [collection]: {
      __args: { filter: { and: [{ id: { in: ids } }, WITH_DELETED] }, first: ids.length },
      edges: { node: { id: true, deletedAt: true } },
    },
  });
  return nodesOf<{ id: string; deletedAt?: string | null }>(result[collection], collection);
};

export const createMissing = async (collection: Collection, records: NewRecord[]) => {
  const ids = records.map(({ id }) => id);
  const saved = new Set((await findSaved(collection, ids)).map(({ id }) => id));
  const missing = records.filter(({ id }) => !saved.has(id));
  if (missing.length === 0) return;
  try {
    await client().mutation({ [CREATE[collection]]: { __args: { data: missing }, id: true } });
  } catch (error) {
    // The same call may have arrived twice at once.
    if ((await findSaved(collection, ids)).length < ids.length) throw error;
  }
};
