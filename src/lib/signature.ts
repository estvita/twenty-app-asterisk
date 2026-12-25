import { createHmac, timingSafeEqual } from 'crypto';

export const TIMESTAMP_HEADER = 'x-asterisk-timestamp';
export const SIGNATURE_HEADER = 'x-asterisk-signature';

const MAX_CLOCK_DIFFERENCE_SECONDS = 300;

// The agent signs in agent/internal/twenty/twenty.go; both tests check the same example.
export const sign = (secret: string, timestamp: string, path: string, body: string) =>
  `sha256=${createHmac('sha256', secret).update(`${timestamp}.${path}.${body}`).digest('hex')}`;

type SignedRequest = {
  secret: string;
  path: string;
  headers: Record<string, string | undefined>;
  body: string;
  nowSeconds?: number;
};

// Why the request is refused, or undefined when it comes from the agent.
export const findSignatureProblem = ({
  secret,
  path,
  headers,
  body,
  nowSeconds = Math.floor(Date.now() / 1000),
}: SignedRequest): string | undefined => {
  const timestamp = headers[TIMESTAMP_HEADER] ?? '';
  const expected = Buffer.from(sign(secret, timestamp, path, body));
  const received = Buffer.from(headers[SIGNATURE_HEADER] ?? '');
  if (expected.length !== received.length || !timingSafeEqual(expected, received)) {
    return 'wrong signature: the secret in config.ini differs from the one in Twenty';
  }
  const difference = Math.abs(nowSeconds - Number(timestamp));
  if (!(difference <= MAX_CLOCK_DIFFERENCE_SECONDS)) {
    return `the agent's clock is ${difference} seconds off`;
  }
  return undefined;
};
