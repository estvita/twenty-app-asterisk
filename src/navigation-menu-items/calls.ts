import { defineNavigationMenuItem, NavigationMenuItemType } from 'twenty-sdk/define';

import { CALLS_MENU_ITEM_UNIVERSAL_IDENTIFIER, CALLS_PAGE_UNIVERSAL_IDENTIFIER } from 'src/constants/universal-identifiers';

// Last in the left menu: Twenty opens the first item after sign-in, and an app must not take that place.
export default defineNavigationMenuItem({
  universalIdentifier: CALLS_MENU_ITEM_UNIVERSAL_IDENTIFIER,
  type: NavigationMenuItemType.PAGE_LAYOUT,
  name: 'Asterisk',
  icon: 'IconPhone',
  position: 110,
  pageLayoutUniversalIdentifier: CALLS_PAGE_UNIVERSAL_IDENTIFIER,
});
