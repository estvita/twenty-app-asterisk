import { Response, type RoutePayload } from 'twenty-sdk/logic-function';

import { SECRET_KEY, SECRET_MIN_LENGTH } from 'src/constants/settings';
import { findSignatureProblem } from 'src/lib/signature';

export type AgentRequest = Pick<RoutePayload, 'headers' | 'rawBody'>;

export const refuse = (status: number, error: string) => new Response({ error }, { status });

// The answer to a request that is not from the agent, or undefined when it is.
export const refuseStranger = (path: string, { headers, rawBody = '' }: AgentRequest) => {
  const secret = process.env[SECRET_KEY] ?? '';
  if (secret.length < SECRET_MIN_LENGTH) return refuse(403, 'set the secret in the settings of the Asterisk app in Twenty');
  const problem = findSignatureProblem({ secret, path, headers, body: rawBody });
  return problem ? refuse(401, problem) : undefined;
};
