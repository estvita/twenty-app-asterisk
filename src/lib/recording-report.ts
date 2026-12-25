import { InvalidReportError } from 'src/lib/call-report';

// What the agent says about a recording, see recording in agent/internal/twenty/twenty.go.
export type RecordingReport = {
  callId: string;
  name: string;
  size: number;
  // Set once the file is uploaded.
  fileId?: string;
};

const UUID = /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i;

export const parseRecordingReport = (body: string): RecordingReport => {
  let data: Record<string, unknown> | null;
  try {
    data = JSON.parse(body);
  } catch {
    throw new InvalidReportError('the body is not JSON');
  }
  const { call_id: callId, name, size, file_id: fileId } = data ?? {};
  if (typeof callId !== 'string' || !callId) throw new InvalidReportError('call_id is missing');
  if (typeof name !== 'string' || !name || name.includes('/')) throw new InvalidReportError('name is not a file name');
  if (typeof size !== 'number' || !Number.isInteger(size) || size <= 0) throw new InvalidReportError('size is not a size');
  if (fileId !== undefined && (typeof fileId !== 'string' || !UUID.test(fileId))) {
    throw new InvalidReportError('file_id is not an id');
  }
  return { callId, name, size, fileId };
};
