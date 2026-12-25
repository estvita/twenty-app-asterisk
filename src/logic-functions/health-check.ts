import { defineHealthCheck } from 'twenty-sdk/define';

import { SECRET_KEY, SECRET_MIN_LENGTH } from 'src/constants/settings';
import { HEALTH_CHECK_UNIVERSAL_IDENTIFIER } from 'src/constants/universal-identifiers';

export default defineHealthCheck({
  universalIdentifier: HEALTH_CHECK_UNIVERSAL_IDENTIFIER,
  name: 'health-check',
  handler: async () => {
    const { length } = process.env[SECRET_KEY] ?? '';
    // Twenty itself reports a missing secret.
    if (length === 0 || length >= SECRET_MIN_LENGTH) return { status: 'OK' };
    return {
      status: 'ERROR',
      title: 'The secret is too short, calls are refused',
      description: `Set a secret of at least ${SECRET_MIN_LENGTH} characters here and in the agent's config.ini.`,
      action: { label: 'Open settings', location: '#settings' },
    };
  },
});
