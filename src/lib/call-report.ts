const DIRECTIONS = ['INBOUND', 'OUTBOUND'] as const;
const STATUSES = ['ANSWERED', 'NO_ANSWER', 'BUSY', 'VOICEMAIL', 'FAILED'] as const;

// A finished call as the agent sends it, see Call in agent/internal/calls/calls.go.
export type CallReport = {
  id: string;
  direction: (typeof DIRECTIONS)[number];
  status: (typeof STATUSES)[number];
  // Empty when the caller hid the number.
  number: string;
  line?: string;
  extension?: string;
  // The context of the client's channel.
  context?: string;
  startedAt: string;
  answeredAt?: string;
  endedAt: string;
};

export class InvalidReportError extends Error {}

export const parseCallReport = (body: string): CallReport => {
  let data: Record<string, unknown>;
  try {
    data = JSON.parse(body);
  } catch {
    throw new InvalidReportError('the body is not JSON');
  }
  if (typeof data !== 'object' || data === null) throw new InvalidReportError('the body is not an object');

  const optionalText = (key: string) => {
    const value = data[key];
    if (value === undefined || value === '') return undefined;
    if (typeof value !== 'string') throw new InvalidReportError(`${key} is not a string`);
    return value;
  };
  const text = (key: string) => {
    const value = optionalText(key);
    if (value === undefined) throw new InvalidReportError(`${key} is missing`);
    return value;
  };
  const oneOf = <T extends string>(key: string, values: readonly T[]) => {
    const value = values.find((candidate) => candidate === data[key]);
    if (!value) throw new InvalidReportError(`${key} is not one of ${values.join(', ')}`);
    return value;
  };
  const time = (value: string | undefined, key: string) => {
    if (value === undefined) return undefined;
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) throw new InvalidReportError(`${key} is not a time`);
    return date.toISOString();
  };

  return {
    id: text('id'),
    direction: oneOf('direction', DIRECTIONS),
    status: oneOf('status', STATUSES),
    number: optionalText('number') ?? '',
    line: optionalText('line'),
    extension: optionalText('extension'),
    context: optionalText('context'),
    startedAt: time(text('started_at'), 'started_at') as string,
    answeredAt: time(optionalText('answered_at'), 'answered_at'),
    endedAt: time(text('ended_at'), 'ended_at') as string,
  };
};
