import { createHash } from 'crypto';

// The same seed always gives the same record id, so a call sent twice is saved once.
export const stableId = (seed: string) => {
  const bytes = createHash('sha256').update(`asterisk:${seed}`).digest().subarray(0, 16);
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  return bytes.toString('hex').replace(/^(.{8})(.{4})(.{4})(.{4})(.{12})$/, '$1-$2-$3-$4-$5');
};
