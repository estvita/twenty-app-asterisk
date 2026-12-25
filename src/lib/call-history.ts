// Twenty's call log as the rows of the Asterisk page.

type Edges<T> = { edges: { node: T }[] } | null | undefined;

type Participant = {
  role: 'FROM' | 'TO';
  handle?: string | null;
  displayName?: string | null;
  personId?: string | null;
  person?: { name?: { firstName?: string | null; lastName?: string | null } | null } | null;
};

export type CallNode = {
  id: string;
  direction: 'INBOUND' | 'OUTBOUND';
  status: string;
  startedAt?: string | null;
  answeredAt?: string | null;
  endedAt?: string | null;
  callParticipants?: Edges<Participant>;
  callRecordings?: Edges<{ audio?: ({ url?: string | null } | null)[] | null }>;
};

export type HistoryItem = {
  id: string;
  isOutgoing: boolean;
  status: string;
  // Empty when the caller hid the number.
  number: string;
  name: string;
  personId: string | null;
  startedAt: string | null;
  // How long they talked; null when nobody answered.
  seconds: number | null;
  recordingUrl: string | null;
};

export const CALL_FIELDS = {
  id: true,
  direction: true,
  status: true,
  startedAt: true,
  answeredAt: true,
  endedAt: true,
  callParticipants: {
    edges: {
      node: {
        role: true,
        handle: true,
        displayName: true,
        personId: true,
        person: { name: { firstName: true, lastName: true } },
      },
    },
  },
  callRecordings: { edges: { node: { audio: { url: true } } } },
};

// The client is the caller of an incoming call and the callee of an outgoing one.
export const toHistoryItem = (call: CallNode): HistoryItem => {
  const isOutgoing = call.direction === 'OUTBOUND';
  const client = call.callParticipants?.edges.find(({ node }) => node.role === (isOutgoing ? 'TO' : 'FROM'))?.node;
  const personName = [client?.person?.name?.firstName, client?.person?.name?.lastName].filter(Boolean).join(' ');
  const number = client?.handle ?? '';
  const files = call.callRecordings?.edges.flatMap(({ node }) => node.audio ?? []) ?? [];
  return {
    id: call.id,
    isOutgoing,
    status: call.status,
    number,
    name: personName || client?.displayName || number,
    personId: client?.personId ?? null,
    startedAt: call.startedAt ?? null,
    seconds:
      call.answeredAt && call.endedAt
        ? Math.max(0, Math.round((Date.parse(call.endedAt) - Date.parse(call.answeredAt)) / 1000))
        : null,
    recordingUrl: files.find((file) => file?.url)?.url ?? null,
  };
};

export type ContactGroup = { count: number; last: HistoryItem; name: string; personId: string | null };

// One row per number, the latest call first.
export const groupByContact = (items: HistoryItem[]): ContactGroup[] => {
  const groups = new Map<string, ContactGroup>();
  for (const item of items) {
    const group = groups.get(item.number);
    if (!group) {
      groups.set(item.number, { count: 1, last: item, name: item.name, personId: item.personId });
      continue;
    }
    group.count += 1;
    // A contact added later is linked only to the newer calls.
    if (!group.personId && item.personId) Object.assign(group, { name: item.name, personId: item.personId });
  }
  return [...groups.values()];
};

// The refreshed first page replaces its older copies; the calls loaded with "Show more" stay below.
export const mergeHistory = (fresh: HistoryItem[], current: HistoryItem[]): HistoryItem[] => {
  const ids = new Set(fresh.map(({ id }) => id));
  return [...fresh, ...current.filter(({ id }) => !ids.has(id))];
};

// A phone number is found by its digits, however it is typed.
export const searchPattern = (query: string) => {
  const digits = query.replace(/\D/g, '');
  return digits && /^[\d\s()+-]+$/.test(query) ? `%${digits}%` : `%${query}%`;
};
