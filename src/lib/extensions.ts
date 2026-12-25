// Extensions of the members by member id. The first extension of a member is the main one.
export type Extensions = Record<string, string[]>;

export const parseExtensions = (value: string | null | undefined): Extensions => (value ? JSON.parse(value) : {});

export const splitExtensions = (text: string) => [...new Set(text.split(/[\s,;]+/).filter(Boolean))];

export const findMemberId = (extensions: Extensions, extension: string) =>
  Object.keys(extensions).find((memberId) => extensions[memberId].includes(extension));

// An extension that another member has too, or undefined. An extension belongs to one member only.
export const findSharedExtension = (extensions: Extensions, memberId: string) => {
  for (const extension of extensions[memberId] ?? []) {
    const otherMemberId = Object.keys(extensions).find((id) => id !== memberId && extensions[id].includes(extension));
    if (otherMemberId) return { extension, otherMemberId };
  }
  return undefined;
};
