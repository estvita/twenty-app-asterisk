import { type PhoneNumber } from 'libphonenumber-js/max';

import { parsePhone } from 'src/lib/phone';
import { client, nodesOf } from 'src/lib/records';
import { stableId } from 'src/lib/stable-id';

type Phone = { number?: string | null; callingCode?: string | null };

type PersonNode = {
  id: string;
  companyId?: string | null;
  name?: { firstName?: string | null; lastName?: string | null } | null;
  phones?: {
    primaryPhoneNumber?: string | null;
    primaryPhoneCallingCode?: string | null;
    additionalPhones?: Phone[] | null;
  } | null;
};

export type Person = { id: string; name: string; companyId: string | null };

const CALLING_CODE_MAX_DIGITS = 3;
const MAX_CANDIDATES = 200;

const PERSON_FIELDS = {
  id: true,
  companyId: true,
  name: { firstName: true, lastName: true },
  phones: {
    primaryPhoneNumber: true,
    primaryPhoneCallingCode: true,
    additionalPhones: { number: true, callingCode: true },
  },
};

const toPerson = ({ id, name, companyId }: PersonNode): Person => ({
  id,
  name: [name?.firstName, name?.lastName].filter(Boolean).join(' ').trim(),
  companyId: companyId ?? null,
});

// Imported people may have a number without a calling code; it is read with the country of the call.
export const hasPhone = ({ phones }: Pick<PersonNode, 'phones'>, phone: PhoneNumber, country?: string) =>
  [
    { number: phones?.primaryPhoneNumber, callingCode: phones?.primaryPhoneCallingCode },
    ...(phones?.additionalPhones ?? []),
  ].some(
    ({ number, callingCode }) =>
      number && parsePhone(callingCode ? `+${callingCode}${number}`.replace('++', '+') : number, country)?.number === phone.number,
  );

const findPeople = async (filter: Record<string, unknown>): Promise<PersonNode[]> => {
  const { people } = await client().query({
    people: {
      __args: { filter, first: MAX_CANDIDATES, orderBy: [{ createdAt: 'AscNullsLast' }] },
      edges: { node: PERSON_FIELDS },
    },
  });
  return nodesOf<PersonNode>(people, 'people');
};

// Twenty keeps the calling code apart from the number, so the filter tries every split of the digits.
const findPerson = async (phone: PhoneNumber, dialled: string, country?: string) => {
  const digits = phone.number.slice(1);
  const splits = Array.from({ length: CALLING_CODE_MAX_DIGITS + 1 }, (_, length) => digits.slice(length));
  const candidates = [...new Set([...splits, dialled.replace(/\D/g, '')])];
  const people = await findPeople({
    or: [
      { phones: { primaryPhoneNumber: { in: candidates } } },
      ...candidates.map((number) => ({ phones: { additionalPhones: { like: `%"${number}"%` } } })),
    ],
  });
  return people.find((person) => hasPhone(person, phone, country));
};

const createPerson = async (phone: PhoneNumber): Promise<Person | undefined> => {
  const id = stableId(`person:${phone.number}`);
  try {
    const { createPerson: created } = await client().mutation({
      createPerson: {
        __args: {
          data: {
            id,
            name: { firstName: phone.number, lastName: '' },
            phones: {
              primaryPhoneNumber: phone.nationalNumber,
              primaryPhoneCallingCode: `+${phone.countryCallingCode}`,
              primaryPhoneCountryCode: phone.country,
            },
          },
        },
        ...PERSON_FIELDS,
      },
    });
    return created ? toPerson(created) : undefined;
  } catch (error) {
    // Another call of the same number created the person meanwhile. Otherwise the person was deleted, and stays
    // deleted, or Twenty refuses new people; the call is saved without a person.
    const [existing] = await findPeople({ id: { eq: id } });
    if (existing && hasPhone(existing, phone)) return toPerson(existing);
    console.warn('Could not create a person for the call', error);
    return undefined;
  }
};

export const findOrCreatePerson = async ({
  phone,
  dialled,
  country,
  canCreate,
}: {
  phone: PhoneNumber;
  dialled: string;
  country?: string;
  canCreate: boolean;
}): Promise<Person | undefined> => {
  const person = await findPerson(phone, dialled, country);
  if (person) return toPerson(person);
  return canCreate ? createPerson(phone) : undefined;
};
