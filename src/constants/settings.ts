// Keys of the application variables.
export const SECRET_KEY = 'ASTERISK_SECRET';
export const CONTEXTS_KEY = 'CONTEXTS';
export const FOUND_CONTEXTS_KEY = 'FOUND_CONTEXTS';
export const SYNC_REQUEST_KEY = 'SYNC_REQUEST';
export const EXTENSIONS_KEY = 'EXTENSIONS';
export const COUNTRY_KEY = 'COUNTRY';
export const VOICEMAIL_KEY = 'VOICEMAIL';
export const RECORDINGS_KEY = 'RECORDINGS';
export const CONTACT_CREATION_KEY = 'CONTACT_CREATION';
export const AGENT_URL_KEY = 'AGENT_URL';
export const DIAL_FORMAT_KEY = 'DIAL_FORMAT';

export const SECRET_MIN_LENGTH = 32;

export const CONTACT_CREATION = { all: 'ALL', outgoing: 'OUTGOING', never: 'NEVER' } as const;

// How the PBX expects a client's number: +77012345678, 77012345678 or, dialed from Kazakhstan, 87012345678.
export const DIAL_FORMAT = { plus: 'PLUS', digits: 'DIGITS', local: 'LOCAL' } as const;
