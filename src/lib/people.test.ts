import { type PhoneNumber } from 'libphonenumber-js/max';
import { describe, expect, it } from 'vitest';

import { hasPhone } from 'src/lib/people';
import { parsePhone } from 'src/lib/phone';

const phone = parsePhone('+77011234567') as PhoneNumber;
const primary = (primaryPhoneNumber: string, primaryPhoneCallingCode = '') => ({
  phones: { primaryPhoneNumber, primaryPhoneCallingCode },
});

describe('hasPhone', () => {
  it('compares the number together with its calling code', () => {
    expect(hasPhone(primary('7011234567', '+7'), phone)).toBe(true);
    expect(hasPhone(primary('7011234567', '7'), phone)).toBe(true);
    expect(hasPhone(primary('7011234567', '+49'), phone)).toBe(false);
    expect(hasPhone({ phones: { additionalPhones: [{ number: '7011234567', callingCode: '+7' }] } }, phone)).toBe(true);
    expect(hasPhone({ phones: null }, phone)).toBe(false);
  });

  it('reads an imported number without a calling code with the country of the call', () => {
    expect(hasPhone(primary('87011234567'), phone, 'KZ')).toBe(true);
    expect(hasPhone(primary('87011234567'), phone, 'DE')).toBe(false);
    expect(hasPhone(primary('+77011234567'), phone)).toBe(true);
  });
});
