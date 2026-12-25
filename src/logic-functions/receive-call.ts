import { defineLogicFunction } from 'twenty-sdk/define';

import { CONTEXTS_KEY, COUNTRY_KEY, VOICEMAIL_KEY } from 'src/constants/settings';
import { RECEIVE_CALL_FUNCTION_UNIVERSAL_IDENTIFIER } from 'src/constants/universal-identifiers';
import { type AgentRequest, refuse, refuseStranger } from 'src/lib/agent-request';
import { logCall } from 'src/lib/call-log';
import { type CallReport, InvalidReportError, parseCallReport } from 'src/lib/call-report';
import { parseChoices } from 'src/lib/contexts';
import { SIGNATURE_HEADER, TIMESTAMP_HEADER } from 'src/lib/signature';

const PATH = '/asterisk/calls';

// The settings decide what the PBX itself does not know: the country of a short number and whether voicemail counts.
const applySettings = (report: CallReport) => {
  const { country } = (report.context && parseChoices(process.env[CONTEXTS_KEY])[report.context]) || {};
  const isVoicemailOff = process.env[VOICEMAIL_KEY] === 'false';
  return {
    ...report,
    country: country || process.env[COUNTRY_KEY] || undefined,
    status: report.status === 'VOICEMAIL' && isVoicemailOff ? ('NO_ANSWER' as const) : report.status,
  };
};

// The agent drops a call only after 400; after any other error it sends the call again later.
export const receiveCall = async (request: AgentRequest) => {
  const refusal = refuseStranger(PATH, request);
  if (refusal) return refusal;

  try {
    const report = parseCallReport(request.rawBody ?? '');
    await logCall(applySettings(report));
    return { id: report.id };
  } catch (error) {
    if (error instanceof InvalidReportError) return refuse(400, error.message);
    throw error;
  }
};

export default defineLogicFunction({
  universalIdentifier: RECEIVE_CALL_FUNCTION_UNIVERSAL_IDENTIFIER,
  name: 'receive-call',
  description: 'Saves a finished call sent by the agent on the PBX.',
  timeoutSeconds: 30,
  handler: receiveCall,
  httpRouteTriggerSettings: {
    path: PATH,
    httpMethod: 'POST',
    // The agent has no Twenty user; its requests are signed with the secret.
    isAuthRequired: false,
    forwardedRequestHeaders: [TIMESTAMP_HEADER, SIGNATURE_HEADER],
  },
});
