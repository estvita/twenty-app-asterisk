# Asterisk

Calls of your Asterisk or FreePBX phone system in Twenty. Every call with a client is saved with its recording and
linked to the person, their company, their opportunities and the member who talked. Members call clients from Twenty
with a click.

## What you get

- **Call log.** Incoming, outgoing, missed, busy and voicemail calls become Twenty's own Calls and appear on the
  timeline of the person, their company and their opportunities.
- **Recordings.** The recording is attached to its call and plays in Twenty. Voicemail messages too.
- **Clients and members.** The client is found by phone number, the member by extension. New people can be added after
  outgoing calls, after all calls, or never.
- **Click-to-call.** Click a number: your own phone rings first, and the PBX calls the client once you have picked up.
- **The Asterisk page** with all calls: search, a list by contact, recordings and a field to dial any number. The same
  list is on the "Phone calls" tab of each person.
- **Settings in Twenty.** An administrator chooses there which PBX contexts are clients and which are employees, and
  who has which extension. Nothing has to be edited on the PBX when they change.

Calls between employees are not saved.

## Requirements

- Twenty 2.75 or later.
- A PBX built on Asterisk 13 or later that gives access to the Asterisk Manager Interface (AMI): Asterisk itself,
  FreePBX, Issabel, or a hardware PBX such as Grandstream UCM, Yeastar or OpenVox.
- A Linux server for the agent, a small program without dependencies. It runs on the PBX server itself. For a hardware
  PBX it runs on another server in the same local network.

Checked so far on Asterisk 24 and on events recorded from FreePBX with Asterisk 22. Please report how it works on
other systems.

## How it works

The app keeps the calls and settings in Twenty. The agent reads the events of the PBX, and once a call is over it sends
one signed message to your Twenty, then the recording. The AMI port stays closed to the internet. If Twenty is not
available, calls wait on the agent's disk for up to 7 days.

## Setup

1. Install the app and open Settings → Apps → Asterisk → **Settings**.
2. **Connection**: press **Generate**, copy the secret for the agent, press **Save**.
3. Install the agent and enter the secret and the App URL in its settings:
   https://github.com/estvita/twenty-app-asterisk/blob/main/agent/README.md
4. **Contexts**: the agent has listed the contexts of your phones and trunks. Mark trunks as External and phones as
   Internal. The usual contexts of FreePBX are marked already.
5. **Extensions**: enter the extensions of each member.
6. Make a test call. It appears on the Asterisk page a few seconds after you hang up.

Click-to-call is optional: Twenty must be able to reach one port of the agent, see the same guide.

## Self-hosted Twenty

A self-hosted server installs the app from npm by itself. No marketplace listing, GitHub account or claim is needed.

**Before you start**

- The server has outgoing access to the npm registry (registry.npmjs.org).
- Logic functions are switched on. Twenty switches them off by default in production: set LOGIC_FUNCTION_TYPE to LOCAL
  or LAMBDA in the environment or in Settings → Admin Panel → Config. LOCAL runs the code of apps on the server itself,
  so use it only with apps you trust.
- The server reaches its own address, the one in SERVER_URL, also from inside its container: apps use the Twenty API at
  that address. If it does not, the agent logs "fetch failed".
- The agent reaches the address of your Twenty. A proxy in front of Twenty must let large recordings through.

**Install**

1. A server admin opens Settings → **Admin Panel** → **Apps** and clicks **Synchronize catalog**. The list is ready in a
   few minutes; without the click the server loads new apps every hour.
2. In **All App Registrations** search for **Asterisk** and open it.
3. Click **Install**, then **Authorize**. Twenty warns that it has not reviewed the app yet.
4. Continue with [Setup](#setup).

On a server with several workspaces, each one can install the app: Settings → Apps → Marketplace, turn on **Show unlisted
apps** in the filter and search for **Asterisk**.

## Pricing

Free, open source under the MIT license.

## Privacy

- **What comes in:** phone numbers, times, results, extensions and recordings of calls with clients. They go from your
  PBX straight to your Twenty and are stored there.
- **What leaves:** the number that a member calls, the member's extension and the settings of the contexts, all to your
  own agent. The app sends nothing to Separator, to AI providers or to any other service, and has no analytics.
- **Control:** recordings can be switched off in the settings, and any context of the PBX can be excluded. Recording
  calls may need the consent of the people who talk; check the law of your country.
- **Deletion:** calls and recordings are ordinary records of Twenty: delete them there. The agent deletes its copy of a
  call after sending it. The recordings on the PBX are not touched.

## Support

Questions and bug reports: https://github.com/estvita/twenty-app-asterisk/issues or support@separator.biz.

Asterisk and FreePBX are trademarks of Sangoma Technologies. This app is not affiliated with Sangoma or Twenty.
