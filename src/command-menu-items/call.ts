import { defineCommandMenuItem, isSelectAll, STANDARD_OBJECT } from 'twenty-sdk/define';

import { CALL_COMMAND_UNIVERSAL_IDENTIFIER, CALLS_COMPONENT_UNIVERSAL_IDENTIFIER } from 'src/constants/universal-identifiers';

// Opens the numbers and the calls of the selected person in the side panel.
export default defineCommandMenuItem({
  universalIdentifier: CALL_COMMAND_UNIVERSAL_IDENTIFIER,
  label: 'Call by phone',
  shortLabel: 'Phone call',
  availabilityType: 'RECORD_SELECTION',
  availabilityObjectUniversalIdentifier: STANDARD_OBJECT.person.universalIdentifier,
  conditionalAvailabilityExpression: !isSelectAll,
  frontComponentUniversalIdentifier: CALLS_COMPONENT_UNIVERSAL_IDENTIFIER,
});
