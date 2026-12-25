import { describe, expect, it } from 'vitest';

import { numberToDial, parsePhone } from 'src/lib/phone';

describe('parsePhone', () => {
  it.each([
    // National numbers of the country of the call
    ['87011234567', 'KZ', '+77011234567'],
    ['7011234567', 'KZ', '+77011234567'],
    ['8 (701) 123-45-67', 'KZ', '+77011234567'],
    ['015112345678', 'DE', '+4915112345678'],
    // A calling code wins over the country
    ['+4915112345678', 'KZ', '+4915112345678'],
    ['004915112345678', 'KZ', '+4915112345678'],
    ['4915112345678', 'KZ', '+4915112345678'],
    ['77011234567', 'KZ', '+77011234567'],
    ['77011234567', undefined, '+77011234567'],
    ['77011234567', 'XX', '+77011234567'],
  ])('reads %s of %s as %s', (value, country, expected) => {
    expect(parsePhone(value, country)?.number).toBe(expected);
  });

  it.each([
    ['', 'KZ'],
    ['anonymous', 'KZ'],
    ['103', 'KZ'],
    ['015112345678', 'KZ'],
    ['87011234567', undefined],
  ])('does not guess %s of %s', (value, country) => {
    expect(parsePhone(value, country)).toBeUndefined();
  });
});

describe('numberToDial', () => {
  it.each([
    ['+77011234567', 'PLUS', 'KZ', '+77011234567'],
    ['+77011234567', undefined, 'KZ', '+77011234567'],
    ['+7 701 123-45-67', 'DIGITS', 'KZ', '77011234567'],
    ['8 (701) 123-45-67', 'DIGITS', 'KZ', '77011234567'],
    ['+77011234567', 'LOCAL', 'KZ', '87011234567'],
    ['+79161234567', 'LOCAL', 'KZ', '89161234567'],
    ['+4915112345678', 'LOCAL', 'KZ', '8104915112345678'],
    ['+4915112345678', 'LOCAL', 'DE', '015112345678'],
    ['+4915112345678', 'LOCAL', 'US', '0114915112345678'],
    // No country, or one where calls abroad need the code of a carrier
    ['+77011234567', 'LOCAL', undefined, '77011234567'],
    ['+77011234567', 'LOCAL', 'BR', '77011234567'],
    // Not a public number
    ['101', 'PLUS', 'KZ', '101'],
    ['Anna', 'PLUS', 'KZ', undefined],
    ['*98', 'PLUS', 'KZ', undefined],
    ['', 'PLUS', 'KZ', undefined],
  ])('dials %s as %s from %s: %s', (value, format, country, expected) => {
    expect(numberToDial(value, format, country)).toBe(expected);
  });
});
