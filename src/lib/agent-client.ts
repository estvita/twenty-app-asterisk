import { AGENT_URL_KEY, SECRET_KEY, SECRET_MIN_LENGTH } from 'src/constants/settings';
import { sign, SIGNATURE_HEADER, TIMESTAMP_HEADER } from 'src/lib/signature';

// Nothing in it when all is well, otherwise a code that describeProblem explains.
export type AgentAnswer = { problem?: string };

// The agent answers a call within 7 seconds.
const TIMEOUT_MS = 15_000;

// Asks the agent of the PBX, see agent/internal/receiver.
export const askAgent = async (path: string, message: Record<string, string>): Promise<AgentAnswer> => {
  const url = process.env[AGENT_URL_KEY];
  const secret = process.env[SECRET_KEY] ?? '';
  if (!url || secret.length < SECRET_MIN_LENGTH) return { problem: 'NOT_SET_UP' };
  const body = JSON.stringify(message);
  const timestamp = String(Math.floor(Date.now() / 1000));
  try {
    const response = await fetch(`${url}${path}`, {
      method: 'POST',
      headers: {
        'content-type': 'application/json',
        [TIMESTAMP_HEADER]: timestamp,
        [SIGNATURE_HEADER]: sign(secret, timestamp, path, body),
      },
      body,
      redirect: 'manual',
      signal: AbortSignal.timeout(TIMEOUT_MS),
    });
    if (response.status === 401) return { problem: 'REFUSED' };
    // Another server at this address answers without these fields.
    const { ok, problem } = (await response.json()) as { ok?: boolean; problem?: string };
    if (ok === true) return {};
    if (problem) return { problem };
    console.warn(`The address of the agent answers with HTTP ${response.status}, but not as the agent`);
  } catch (error) {
    console.warn('The agent does not answer', error);
  }
  return { problem: 'UNREACHABLE' };
};
