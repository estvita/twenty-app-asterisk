import { definePageLayoutTab, PageLayoutTabLayoutMode, STANDARD_PAGE_LAYOUT } from 'twenty-sdk/define';

import {
  CALLS_COMPONENT_UNIVERSAL_IDENTIFIER,
  PERSON_CALLS_TAB_UNIVERSAL_IDENTIFIER,
  PERSON_CALLS_WIDGET_UNIVERSAL_IDENTIFIER,
} from 'src/constants/universal-identifiers';

// The tab of a person with their numbers to call and their calls.
export default definePageLayoutTab({
  universalIdentifier: PERSON_CALLS_TAB_UNIVERSAL_IDENTIFIER,
  pageLayoutUniversalIdentifier: STANDARD_PAGE_LAYOUT.personRecordPage.universalIdentifier,
  title: 'Phone calls',
  position: 910,
  icon: 'IconPhone',
  layoutMode: PageLayoutTabLayoutMode.VERTICAL_LIST,
  widgets: [
    {
      universalIdentifier: PERSON_CALLS_WIDGET_UNIVERSAL_IDENTIFIER,
      title: 'Phone calls',
      type: 'FRONT_COMPONENT',
      configuration: {
        configurationType: 'FRONT_COMPONENT',
        frontComponentUniversalIdentifier: CALLS_COMPONENT_UNIVERSAL_IDENTIFIER,
      },
    },
  ],
});
