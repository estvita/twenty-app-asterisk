import { definePageLayout, PageLayoutTabLayoutMode } from 'twenty-sdk/define';

import {
  CALLS_COMPONENT_UNIVERSAL_IDENTIFIER,
  CALLS_PAGE_TAB_UNIVERSAL_IDENTIFIER,
  CALLS_PAGE_UNIVERSAL_IDENTIFIER,
  CALLS_PAGE_WIDGET_UNIVERSAL_IDENTIFIER,
} from 'src/constants/universal-identifiers';

// The page of the left menu: a number to dial and the calls of the workspace.
export default definePageLayout({
  universalIdentifier: CALLS_PAGE_UNIVERSAL_IDENTIFIER,
  name: 'Asterisk',
  type: 'STANDALONE_PAGE',
  tabs: [
    {
      universalIdentifier: CALLS_PAGE_TAB_UNIVERSAL_IDENTIFIER,
      title: 'Phone calls',
      position: 0,
      icon: 'IconPhone',
      layoutMode: PageLayoutTabLayoutMode.VERTICAL_LIST,
      widgets: [
        {
          universalIdentifier: CALLS_PAGE_WIDGET_UNIVERSAL_IDENTIFIER,
          title: 'Phone calls',
          type: 'FRONT_COMPONENT',
          configuration: {
            configurationType: 'FRONT_COMPONENT',
            frontComponentUniversalIdentifier: CALLS_COMPONENT_UNIVERSAL_IDENTIFIER,
          },
        },
      ],
    },
  ],
});
