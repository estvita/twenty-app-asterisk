import { defineLogicFunction } from 'twenty-sdk/define';
import { type RoutePayload } from 'twenty-sdk/logic-function';

import { AGENT_URL_KEY, COUNTRY_KEY, DIAL_FORMAT_KEY, EXTENSIONS_KEY } from 'src/constants/settings';
import { DIAL_FUNCTION_UNIVERSAL_IDENTIFIER } from 'src/constants/universal-identifiers';
import { type AgentAnswer, askAgent } from 'src/lib/agent-client';
import { parseExtensions } from 'src/lib/extensions';
import { numberToDial } from 'src/lib/phone';

export type DialRequest = { to?: string };

// The member's own phone rings first; the PBX calls the client once the member has picked up.
export const dial = async (
  { body }: Pick<RoutePayload<DialRequest>, 'body'>,
  { workspaceMemberId }: { workspaceMemberId: string | null },
): Promise<AgentAnswer> => {
  if (!process.env[AGENT_URL_KEY]) return { problem: 'NOT_SET_UP' };
  const extension = workspaceMemberId && parseExtensions(process.env[EXTENSIONS_KEY])[workspaceMemberId]?.[0];
  if (!extension) return { problem: 'NO_EXTENSION' };
  const number = numberToDial(String(body?.to ?? ''), process.env[DIAL_FORMAT_KEY], process.env[COUNTRY_KEY]);
  if (!number) return { problem: 'WRONG_NUMBER' };
  return askAgent('/dial', { extension, number });
};

export default defineLogicFunction({
  universalIdentifier: DIAL_FUNCTION_UNIVERSAL_IDENTIFIER,
  name: 'dial',
  description: 'Calls a number from the phone of the member who asks.',
  timeoutSeconds: 30,
  handler: dial,
  httpRouteTriggerSettings: { path: '/asterisk/dial', httpMethod: 'POST', isAuthRequired: true },
});
