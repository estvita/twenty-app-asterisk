export const CONTEXT_KINDS = ['external', 'internal', 'exclude'] as const;
export type ContextKind = (typeof CONTEXT_KINDS)[number];

// What the administrator chose, by context name. The country is for numbers without a calling code.
export type ContextChoices = Record<string, { kind: ContextKind; country?: string }>;

const PROBLEMS = ['DISCONNECTED', 'FORBIDDEN', 'FAILED'] as const;

// The contexts of the PBX as the agent found them, see agent/internal/contexts.
export type FoundContexts = {
  contexts: { name: string; endpoints: string[]; total: number }[];
  problem?: (typeof PROBLEMS)[number];
  // The press of the Sync button that this list answers.
  request?: string;
  at: string;
};

export class InvalidContextsError extends Error {}

export const parseChoices = (value: string | null | undefined): ContextChoices => (value ? JSON.parse(value) : {});

export const parseFound = (value: string | null | undefined): FoundContexts | undefined =>
  value ? JSON.parse(value) : undefined;

// The names that FreePBX gives to its phones and trunks, so an ordinary PBX works before anything is chosen.
const usualKind = (name: string): ContextKind | undefined => {
  if (name === 'from-internal') return 'internal';
  if (name === 'from-pstn' || name.startsWith('from-trunk')) return 'external';
  return undefined;
};

export const kindOf = (choices: ContextChoices, name: string): ContextKind | undefined =>
  choices[name]?.kind ?? usualKind(name);

export const contextNames = (choices: ContextChoices, found: FoundContexts | undefined) =>
  [...new Set([...(found?.contexts ?? []).map(({ name }) => name), ...Object.keys(choices)])].sort();

// The kinds for the agent; it leaves out the contexts that have none.
export const kindsByName = (choices: ContextChoices, found: FoundContexts | undefined): Record<string, ContextKind> =>
  Object.fromEntries(
    contextNames(choices, found).flatMap((name) => {
      const kind = kindOf(choices, name);
      return kind ? [[name, kind]] : [];
    }),
  );

const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === 'object' && value !== null;

// The found contexts of the agent's report, or undefined when it has nothing new.
export const parseContextsReport = (body: string, now = new Date()): FoundContexts | undefined => {
  let data: unknown;
  try {
    data = JSON.parse(body);
  } catch {
    throw new InvalidContextsError('the body is not JSON');
  }
  if (!isRecord(data)) throw new InvalidContextsError('the body is not an object');
  const { found } = data;
  if (found === undefined) return undefined;
  if (!isRecord(found) || !Array.isArray(found.contexts)) throw new InvalidContextsError('found has no contexts');
  return {
    contexts: found.contexts.map((context) => {
      if (!isRecord(context) || typeof context.name !== 'string' || !Array.isArray(context.endpoints)) {
        throw new InvalidContextsError('a context has no name or endpoints');
      }
      return { name: context.name, endpoints: context.endpoints.map(String), total: Number(context.total) || 0 };
    }),
    problem: PROBLEMS.find((problem) => problem === found.problem),
    request: typeof found.request === 'string' ? found.request : undefined,
    at: now.toISOString(),
  };
};
