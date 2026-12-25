import { defineLogicFunction } from 'twenty-sdk/define';

import { CHECK_AGENT_FUNCTION_UNIVERSAL_IDENTIFIER } from 'src/constants/universal-identifiers';
import { askAgent } from 'src/lib/agent-client';

export default defineLogicFunction({
  universalIdentifier: CHECK_AGENT_FUNCTION_UNIVERSAL_IDENTIFIER,
  name: 'check-agent',
  description: 'Tells the settings page whether Twenty reaches the agent and the agent may place calls.',
  timeoutSeconds: 30,
  handler: () => askAgent('/check', {}),
  httpRouteTriggerSettings: { path: '/asterisk/check', httpMethod: 'POST', isAuthRequired: true },
});
