import { CoreApiClient } from 'twenty-client-sdk/core';
import { MetadataApiClient } from 'twenty-client-sdk/metadata';

import { APPLICATION_UNIVERSAL_IDENTIFIER } from 'src/constants/universal-identifiers';

export type Member = { id: string; name: string; avatarUrl: string | null };

const MEMBERS_PER_PAGE = 200;

// Values as saved; the ones given to the page when it opened may be older. A secret comes masked.
export const loadVariables = async (): Promise<Record<string, string>> => {
  const { findOneApplication } = await new MetadataApiClient().query({
    findOneApplication: {
      __args: { universalIdentifier: APPLICATION_UNIVERSAL_IDENTIFIER },
      applicationVariables: { key: true, value: true },
    },
  });
  if (!findOneApplication) throw new Error('Twenty returned no application');
  return Object.fromEntries(
    (findOneApplication.applicationVariables ?? []).map(({ key, value }: { key: string; value: string }) => [key, value]),
  );
};

export const saveVariable = async (key: string, value: string) => {
  await new MetadataApiClient().mutation({ updateOneApplicationVariable: { __args: { key, value } } });
};

type MemberNode = {
  id: string;
  name?: { firstName?: string | null; lastName?: string | null } | null;
  userEmail?: string | null;
  avatarUrl?: string | null;
};

export const loadMembers = async (): Promise<Member[]> => {
  const members: Member[] = [];
  let after: string | undefined;
  do {
    const { workspaceMembers } = await new CoreApiClient().query({
      workspaceMembers: {
        __args: { first: MEMBERS_PER_PAGE, ...(after ? { after } : {}) },
        edges: { node: { id: true, name: { firstName: true, lastName: true }, userEmail: true, avatarUrl: true } },
        pageInfo: { hasNextPage: true, endCursor: true },
      },
    });
    if (!workspaceMembers) throw new Error('Twenty returned no members');
    members.push(
      ...workspaceMembers.edges.map(({ node }: { node: MemberNode }) => ({
        id: node.id,
        name: `${node.name?.firstName ?? ''} ${node.name?.lastName ?? ''}`.trim() || (node.userEmail ?? ''),
        avatarUrl: node.avatarUrl || null,
      })),
    );
    after = workspaceMembers.pageInfo.hasNextPage ? (workspaceMembers.pageInfo.endCursor ?? undefined) : undefined;
  } while (after);
  return members.sort((a, b) => a.name.localeCompare(b.name));
};
