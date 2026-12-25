type Translate = (text: string, values?: Record<string, string>) => string;

// Why a call from Twenty is not possible: the codes of the agent, see agent/internal/dialer, and of the app itself.
export const describeProblem = (t: Translate, problem: string): string => {
  switch (problem) {
    case 'NOT_SET_UP':
      return t('Calls from Twenty are not set up. An administrator does it in Settings → Apps → Asterisk → Settings.');
    case 'NO_EXTENSION':
      return t('You have no extension. An administrator adds it in Settings → Apps → Asterisk → Settings.');
    case 'WRONG_NUMBER':
      return t('This is not a phone number.');
    case 'UNREACHABLE':
      return t('Twenty does not reach the agent. Check its address, the open port and that the agent is running.');
    case 'REFUSED':
      return t('The agent refuses Twenty. Check that its config.ini has the same secret and that its server has the right time.');
    case 'DISCONNECTED':
      return t('The agent has no connection to Asterisk. Check the AMI address, user and password in its config.ini.');
    case 'FORBIDDEN':
      return t('Asterisk does not let the agent call. Give the AMI user the "system" and "originate" write permissions.');
    case 'NO_PHONE':
      return t('The PBX has no phone with your extension.');
    case 'UNAVAILABLE':
      return t('Your phone is busy or not connected to the PBX.');
    case 'RINGING':
      return t('Your phone is already ringing.');
    default:
      return t('Asterisk did not place the call. The log of the agent tells why.');
  }
};
