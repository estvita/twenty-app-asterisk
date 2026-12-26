# Changelog

The app and the agent have the same version.

## 0.1.2

- Agent: an incoming call that is handed over to a queue with a mobile phone shows the mobile, not the phone or the bot
  that answered first.
- Agent: the log tells a request without a signature from one with a wrong secret.
- Agent guide: reloading the AMI users, and click-to-call behind nginx.

## 0.1.1

- README: the shorter way to install the app on a self-hosted Twenty, and what the server needs.

## 0.1.0

First release.

- Finished calls of Asterisk 13 and later in Twenty's Calls, linked to people, companies, opportunities and members.
- Recordings and voicemail messages attached to their calls.
- Click-to-call: the phone of the member rings first, then the PBX calls the client.
- The Asterisk page, the "Phone calls" tab of a person and the command "Call by phone".
- Settings page: secret, contexts, extensions, country, recordings, voicemail, click-to-call and contact creation.
- The agent for Linux on amd64, arm64, armv7 and 386.
- English and Russian.
