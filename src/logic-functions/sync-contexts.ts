import { defineLogicFunction } from 'twenty-sdk/define';

import { CONTEXTS_KEY, FOUND_CONTEXTS_KEY, SYNC_REQUEST_KEY } from 'src/constants/settings';
import { SYNC_CONTEXTS_FUNCTION_UNIVERSAL_IDENTIFIER } from 'src/constants/universal-identifiers';
import { type AgentRequest, refuse, refuseStranger } from 'src/lib/agent-request';
import { InvalidContextsError, kindsByName, parseChoices, parseContextsReport, parseFound } from 'src/lib/contexts';
import { saveVariable } from 'src/lib/settings-api';
import { SIGNATURE_HEADER, TIMESTAMP_HEADER } from 'src/lib/signature';

const PATH = '/asterisk/contexts';

// The agent asks regularly, so that Twenty needs no access to the PBX.
export const syncContexts = async (request: AgentRequest) => {
  const refusal = refuseStranger(PATH, request);
  if (refusal) return refusal;

  try {
    const news = parseContextsReport(request.rawBody ?? '');
    if (news) await saveVariable(FOUND_CONTEXTS_KEY, JSON.stringify(news));
    const found = news ?? parseFound(process.env[FOUND_CONTEXTS_KEY]);
    return {
      contexts: kindsByName(parseChoices(process.env[CONTEXTS_KEY]), found),
      request: process.env[SYNC_REQUEST_KEY] ?? '',
    };
  } catch (error) {
    if (error instanceof InvalidContextsError) return refuse(400, error.message);
    throw error;
  }
};

export default defineLogicFunction({
  universalIdentifier: SYNC_CONTEXTS_FUNCTION_UNIVERSAL_IDENTIFIER,
  name: 'sync-contexts',
  description: 'Takes the contexts found on the PBX and returns what the administrator chose for them.',
  timeoutSeconds: 30,
  handler: syncContexts,
  httpRouteTriggerSettings: {
    path: PATH,
    httpMethod: 'POST',
    isAuthRequired: false,
    forwardedRequestHeaders: [TIMESTAMP_HEADER, SIGNATURE_HEADER],
  },
});
