import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { attachRecording, createUpload, findCallToRecord } from 'src/lib/call-recording';
import { sign } from 'src/lib/signature';
import { receiveRecording } from 'src/logic-functions/receive-recording';

vi.mock('src/lib/call-recording', () => ({ attachRecording: vi.fn(), createUpload: vi.fn(), findCallToRecord: vi.fn() }));

const secret = '0123456789abcdef0123456789abcdef';
const fileId = '72f7a177-6e9f-4024-8ec5-eae21a2763b6';
const report = { call_id: '1.1', name: 'a.wav', size: 100 };
const call = { id: 'c', title: 'Call', status: 'ANSWERED' };
const target = { file_id: fileId, url: 'https://storage/file', content_type: 'audio/x' };
const done = { id: '1.1', upload: null };

const send = async (message: unknown, path = '/asterisk/recordings') => {
  const body = JSON.stringify(message);
  const timestamp = String(Math.floor(Date.now() / 1000));
  const headers = { 'x-asterisk-timestamp': timestamp, 'x-asterisk-signature': sign(secret, timestamp, path, body) };
  return (await receiveRecording({ headers, rawBody: body })) as { status?: number };
};

describe('receiveRecording', () => {
  beforeEach(() => {
    vi.stubEnv('ASTERISK_SECRET', secret);
    vi.mocked(findCallToRecord).mockResolvedValue(call);
    vi.mocked(createUpload).mockResolvedValue(target);
  });
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.resetAllMocks();
  });

  it('gives an address and attaches the uploaded file', async () => {
    expect(await send(report)).toEqual({ id: '1.1', upload: target });
    expect(createUpload).toHaveBeenCalledWith('a.wav', 100);
    expect(attachRecording).not.toHaveBeenCalled();
    expect(await send({ ...report, file_id: fileId })).toEqual(done);
    expect(attachRecording).toHaveBeenCalledWith('1.1', call, fileId, 'a.wav');
  });

  it('needs no file when recordings are off or the call has no use for it', async () => {
    vi.mocked(findCallToRecord).mockResolvedValue(undefined);
    expect(await send(report)).toEqual(done);
    expect(await send({ ...report, file_id: fileId })).toEqual(done);
    vi.mocked(findCallToRecord).mockResolvedValue(call);
    vi.stubEnv('RECORDINGS', 'false');
    expect(await send(report)).toEqual(done);
    expect(createUpload).not.toHaveBeenCalled();
    expect(attachRecording).not.toHaveBeenCalled();
  });

  it('refuses strangers and bad data, and lets the agent retry after an error', async () => {
    expect((await send(report, '/asterisk/calls')).status).toBe(401);
    for (const bad of [null, {}, { ...report, name: 'a/b.wav' }, { ...report, size: 0 }, { ...report, file_id: 'x' }]) {
      expect((await send(bad)).status).toBe(400);
    }
    vi.mocked(attachRecording).mockRejectedValue(new Error('Twenty is busy'));
    await expect(send({ ...report, file_id: fileId })).rejects.toThrow('Twenty is busy');
  });
});
