import { describe, expect, it } from 'vitest';

import { findMemberId, findSharedExtension, parseExtensions, splitExtensions } from 'src/lib/extensions';

describe('extensions', () => {
  it('reads what the administrator typed', () => {
    expect(splitExtensions(' 101, 201;101 user-1 ')).toEqual(['101', '201', 'user-1']);
    expect(splitExtensions(' , ')).toEqual([]);
    expect(parseExtensions('')).toEqual({});
  });

  it('finds the member of an extension', () => {
    const extensions = { ann: ['101', '201'], bob: ['102'] };
    expect(findMemberId(extensions, '201')).toBe('ann');
    expect(findMemberId(extensions, '10')).toBeUndefined();
  });

  it('finds an extension of two members', () => {
    const extensions = { ann: ['101'], bob: ['102', '101'], eve: ['103'] };
    expect(findSharedExtension(extensions, 'bob')).toEqual({ extension: '101', otherMemberId: 'ann' });
    expect(findSharedExtension(extensions, 'eve')).toBeUndefined();
    expect(findSharedExtension(extensions, 'nobody')).toBeUndefined();
  });
});
