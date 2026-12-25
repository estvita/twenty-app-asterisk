import { MetadataApiClient } from 'twenty-client-sdk/metadata';

import { CALL_RECORDING_AUDIO_FIELD_UNIVERSAL_IDENTIFIER } from 'src/constants/universal-identifiers';
import { client, createMissing, findSaved, nodesOf } from 'src/lib/records';
import { stableId } from 'src/lib/stable-id';

type RecordedCall = {
  id: string;
  title?: string | null;
  status?: string | null;
  startedAt?: string | null;
  answeredAt?: string | null;
  endedAt?: string | null;
};

const recordingIdOf = (pbxCallId: string) => stableId(`recording:${pbxCallId}`);

// The saved call, unless it needs no recording: it was deleted, counts as missed or already has one.
export const findCallToRecord = async (pbxCallId: string): Promise<RecordedCall | undefined> => {
  const [{ calls }, saved] = await Promise.all([
    client().query({
      calls: {
        __args: { filter: { id: { eq: stableId(`call:${pbxCallId}`) } }, first: 1 },
        edges: { node: { id: true, title: true, status: true, startedAt: true, answeredAt: true, endedAt: true } },
      },
    }),
    findSaved('callRecordings', [recordingIdOf(pbxCallId)]),
  ]);
  const [call] = nodesOf<RecordedCall>(calls, 'calls');
  return saved.length === 0 && (call?.status === 'ANSWERED' || call?.status === 'VOICEMAIL') ? call : undefined;
};

// Where the agent uploads the file. The body of a request to the app is text and limited in size, so the file itself
// goes past the app.
export const createUpload = async (name: string, size: number) => {
  const { createFileUpload: target } = await new MetadataApiClient().mutation({
    createFileUpload: {
      __args: {
        filename: name,
        size,
        fileFolder: 'FilesField',
        fieldMetadataUniversalIdentifier: CALL_RECORDING_AUDIO_FIELD_UNIVERSAL_IDENTIFIER,
      },
      fileId: true,
      uploadUrl: true,
      contentType: true,
    },
  });
  if (!target) throw new Error('Twenty gave no address for the file');
  return { file_id: target.fileId, url: target.uploadUrl, content_type: target.contentType };
};

export const attachRecording = async (pbxCallId: string, call: RecordedCall, fileId: string, name: string) => {
  await new MetadataApiClient().mutation({ completeFileUpload: { __args: { fileId }, id: true } });
  await createMissing('callRecordings', [
    {
      id: recordingIdOf(pbxCallId),
      title: call.title,
      status: 'COMPLETED',
      startedAt: call.answeredAt ?? call.startedAt ?? null,
      endedAt: call.endedAt ?? null,
      audio: [{ fileId, label: name }],
      callId: call.id,
    },
  ]);
};
