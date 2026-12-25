import { type CountryCode, isSupportedCountry, parsePhoneNumberFromString, type PhoneNumber } from 'libphonenumber-js/max';

import { DIAL_FORMAT } from 'src/constants/settings';

const parseValid = (value: string, country?: CountryCode) => {
  const phone = parsePhoneNumberFromString(value, country);
  return phone?.isValid() ? phone : undefined;
};

// A number as the PBX has it: with a calling code (+49…, 0049…, 49…) or a national one of the given country.
export const parsePhone = (value: string, country?: string): PhoneNumber | undefined => {
  const number = value.replace(/[^\d+]/g, '').replace(/^00/, '+');
  if (number.startsWith('+')) return parseValid(number);
  const national = country && isSupportedCountry(country) ? parseValid(number, country) : undefined;
  return national ?? parseValid(`+${number}`);
};

// What the PBX is to dial, or undefined when the value is not a number.
export const numberToDial = (value: string, format?: string, country?: string): string | undefined => {
  const phone = parsePhone(value, country);
  if (!phone) {
    // A short number, such as a colleague's extension.
    const number = value.replace(/[\s().-]/g, '');
    return /^\+?\d{2,20}$/.test(number) ? number : undefined;
  }
  if (format === DIAL_FORMAT.local && country && isSupportedCountry(country)) {
    // Undefined for calls abroad from a country where they need the code of a carrier.
    const local = phone.format('IDD', { fromCountry: country });
    if (local) return local.replace(/\D/g, '');
  }
  return format === DIAL_FORMAT.digits || format === DIAL_FORMAT.local ? phone.number.slice(1) : phone.number;
};
