import {
  defineApplicationRole,
  STANDARD_OBJECT_UNIVERSAL_IDENTIFIERS,
  SystemPermissionFlag,
} from 'twenty-sdk/define';

import {
  CALL_OBJECT_UNIVERSAL_IDENTIFIER,
  CALL_PARTICIPANT_OBJECT_UNIVERSAL_IDENTIFIER,
  CALL_RECORDING_OBJECT_UNIVERSAL_IDENTIFIER,
  CALL_TARGET_OBJECT_UNIVERSAL_IDENTIFIER,
  DEFAULT_ROLE_UNIVERSAL_IDENTIFIER,
} from 'src/constants/universal-identifiers';

const read = (objectUniversalIdentifier: string) => ({ objectUniversalIdentifier, canReadAllRecords: true });
const readAndCreate = (objectUniversalIdentifier: string) => ({
  ...read(objectUniversalIdentifier),
  canCreateAllRecords: true,
});

export default defineApplicationRole({
  universalIdentifier: DEFAULT_ROLE_UNIVERSAL_IDENTIFIER,
  label: 'Asterisk call log',
  description: 'Saves calls of the PBX with their recordings and links them to people, companies, opportunities and workspace members.',
  recordsPermissions: {
    canReadAllRecords: false,
    canCreateAllRecords: false,
    canUpdateAllRecords: false,
    canSoftDeleteAllRecords: false,
    canDestroyAllRecords: false,
    objects: [
      readAndCreate(CALL_OBJECT_UNIVERSAL_IDENTIFIER),
      readAndCreate(CALL_PARTICIPANT_OBJECT_UNIVERSAL_IDENTIFIER),
      readAndCreate(CALL_TARGET_OBJECT_UNIVERSAL_IDENTIFIER),
      readAndCreate(CALL_RECORDING_OBJECT_UNIVERSAL_IDENTIFIER),
      readAndCreate(STANDARD_OBJECT_UNIVERSAL_IDENTIFIERS.person.universalIdentifier),
      // Twenty links a call only to records that the app may read.
      read(STANDARD_OBJECT_UNIVERSAL_IDENTIFIERS.company.universalIdentifier),
      read(STANDARD_OBJECT_UNIVERSAL_IDENTIFIERS.opportunity.universalIdentifier),
      read(STANDARD_OBJECT_UNIVERSAL_IDENTIFIERS.workspaceMember.universalIdentifier),
    ],
  },
  // UPLOAD_FILE is for recordings. The settings page reads and saves the app's own variables, which Twenty allows only
  // with WORKSPACE_APPS.
  permissionFlagUniversalIdentifiers: [SystemPermissionFlag.WORKSPACE_APPS, SystemPermissionFlag.UPLOAD_FILE],
  canUpdateAllSettings: false,
  canBeAssignedToAgents: false,
  canBeAssignedToUsers: false,
  canBeAssignedToApiKeys: false,
});
