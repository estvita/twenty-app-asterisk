import { defineLogicFunction } from 'twenty-sdk/define';

import { RECORDINGS_KEY } from 'src/constants/settings';
import { RECEIVE_RECORDING_FUNCTION_UNIVERSAL_IDENTIFIER } from 'src/constants/universal-identifiers';
import { type AgentRequest, refuse, refuseStranger } from 'src/lib/agent-request';
import { attachRecording, createUpload, findCallToRecord } from 'src/lib/call-recording';
import { InvalidReportError } from 'src/lib/call-report';
import { parseRecordingReport } from 'src/lib/recording-report';
import { SIGNATURE_HEADER, TIMESTAMP_HEADER } from 'src/lib/signature';

const PATH = '/asterisk/recordings';

// The agent asks twice: for an address to upload the file to and, after the upload, to attach the file to the call.
// An answer without an address means that there is nothing more to do.
export const receiveRecording = async (request: AgentRequest) => {
  const refusal = refuseStranger(PATH, request);
  if (refusal) return refusal;

  try {
    const { callId, name, size, fileId } = parseRecordingReport(request.rawBody ?? '');
    const done = { id: callId, upload: null };
    if (process.env[RECORDINGS_KEY] === 'false') return done;
    const call = await findCallToRecord(callId);
    if (!call) return done;
    if (!fileId) return { id: callId, upload: await createUpload(name, size) };
    await attachRecording(callId, call, fileId, name);
    return done;
  } catch (error) {
    if (error instanceof InvalidReportError) return refuse(400, error.message);
    throw error;
  }
};

export default defineLogicFunction({
  universalIdentifier: RECEIVE_RECORDING_FUNCTION_UNIVERSAL_IDENTIFIER,
  name: 'receive-recording',
  description: 'Attaches the recording of a call that the agent uploads to the storage of Twenty.',
  timeoutSeconds: 60,
  handler: receiveRecording,
  httpRouteTriggerSettings: {
    path: PATH,
    httpMethod: 'POST',
    isAuthRequired: false,
    forwardedRequestHeaders: [TIMESTAMP_HEADER, SIGNATURE_HEADER],
  },
});
