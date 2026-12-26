# The agent

`twenty-agent` is one small program for Linux without dependencies. It reads the events of the PBX over the Asterisk
Manager Interface (AMI), sends each finished call and its recording to Twenty, and places the calls that members start
in Twenty.

## Where to install it

- **Asterisk, FreePBX, Issabel and other software PBXs**: on the server of the PBX.
- **Hardware PBXs** (Grandstream UCM, Yeastar, OpenVox and others): nothing can be installed on the device itself, so
  the agent goes on a separate Linux server in the **same local network**. This keeps the network delay low, and AMI,
  which is not encrypted, stays inside your network.

## Install

1. Add an AMI user, in `/etc/asterisk/manager.conf` or in FreePBX under Settings → Asterisk Manager Users:

   ```ini
   [twenty-agent]
   secret = <password>
   deny = 0.0.0.0/0.0.0.0
   permit = 127.0.0.1/255.255.255.255
   read = call,dialplan,user
   write = system,reporting,originate
   ```

   Asterisk lists PJSIP phones and trunks only with the `system` permission. Without it contexts still appear, but only
   as calls use them, and click-to-call does not work. `originate` is only for click-to-call.

   Asterisk knows the user after a reload, which does not interrupt calls. FreePBX does it with **Apply Config**:

   ```bash
   asterisk -rx "manager reload"
   ```

   On a hardware PBX add the user in its web interface and permit the address of the agent's server.

2. Download the program as root. Take `amd64`, `arm64`, `armv7` or `386`, whichever fits the server (`uname -m`):

   ```bash
   curl -fsSL https://github.com/estvita/twenty-app-asterisk/releases/latest/download/twenty-agent-linux-amd64.tar.gz | tar xz
   cd twenty-agent-linux-amd64
   ```

   Checksums are in `SHA256SUMS` of the [release](https://github.com/estvita/twenty-app-asterisk/releases/latest).

3. On a separate server create the user of the service; on a PBX it exists already:

   ```bash
   useradd --system --shell /usr/sbin/nologin asterisk
   ```

4. Install the program, its settings and the service:

   ```bash
   install -m 755 twenty-agent /usr/local/bin/
   install -d /etc/twenty-agent
   install -m 640 -g asterisk config.ini /etc/twenty-agent/
   install -d -m 700 -o asterisk -g asterisk /var/lib/twenty-agent
   install -m 644 twenty-agent.service /etc/systemd/system/
   ```

5. Fill in `/etc/twenty-agent/config.ini`:

   - `url`: the **App URL** from Twenty, Settings → Apps → Asterisk → Overview → Show advanced settings;
   - `secret`: the one from Settings → Apps → Asterisk → Settings → Connection;
   - the AMI user and password and, for a separate server, the address of the PBX and the place of the
     [recordings](#recordings).

6. Try it. This shows the contexts in Twenty and prints each finished call instead of sending it:

   ```bash
   sudo -u asterisk twenty-agent -dry-run -verbose
   ```

7. Start the service. Its log is in `journalctl -u twenty-agent`:

   ```bash
   systemctl daemon-reload
   systemctl enable --now twenty-agent
   ```

To update, download the new version, install the program over the old one and restart the service.

The agent asks Twenty for changed settings every 30 seconds, so without click-to-call the PBX needs no open ports. Each
check is one short run of a function in Twenty. Where runs are paid for, as in Twenty Cloud, set a longer `check_every`
in `config.ini`: changes and the Sync button then take longer.

## Contexts

The contexts of phones and trunks tell clients from employees. The agent finds them on the PBX, and a Twenty
administrator chooses what each one means, on the settings page of the app:

- **External**: trunks, where clients call from;
- **Internal**: phones of employees;
- **Exclude**: calls that Twenty does not need, such as a door phone.

`from-internal`, `from-pstn` and `from-trunk…` of FreePBX are set from the start. New contexts appear on the page when
the agent connects to Asterisk, when a call uses one, or when you press **Sync with the PBX**.

Calls are saved once there is at least one external and one internal context.

## What is reported

One message per call, after the call is over: direction, client's number, company number, employee's extension, start,
answer and end time, and the status: answered, not answered, busy, voicemail or failed.

Not reported: calls between employees, service codes, and calls that touch an excluded context. `-verbose` logs why a
call was not reported.

| Case | Extension in the report |
| --- | --- |
| Group or queue | the phone that answered |
| Transfer of an incoming call | the last phone that answered |
| Queue that calls a mobile | the number of the mobile, as the queue dials it |
| Transfer of an outgoing call | the employee who placed the call |
| Missed call | the phone that rang last |

If Twenty is not available, calls wait on the agent's disk for up to 7 days. Later they move to the `calls/failed` folder
of `/var/lib/twenty-agent`.

A call that is deleted in Twenty does not come back. Calls are not linked to a person who is added later.

## Numbers from other countries

A number with a calling code (`+49…`, `0049…`, `49…`) is recognized by itself. The country in the settings of the app
applies only to numbers without one, such as `030…` in Germany. A trunk of another country can have its own: enter it
next to the external context.

## Recordings

The agent does not record: it takes the files that Asterisk makes, so switch recording on in the PBX. A file follows
about 10 seconds after its call and goes straight to the file storage of Twenty. The original stays on the PBX.

- Answered calls and voicemail messages have recordings.
- Files keep their format. Browsers play `wav` and `mp3`; `gsm` and `wav49` can only be downloaded.
- A proxy in front of a self-hosted Twenty must let large files through. A `wav` takes about 1 MB a minute; Cloudflare
  stops at 100 MB on its free plan.
- A file that is not there yet is expected for a day, and other files wait for Twenty for up to 7 days. Then the agent
  gives up and keeps a note in the `recordings/failed` folder of `/var/lib/twenty-agent`.
- Recordings are switched off in the settings of the app, under **Calls**.

When the agent runs on the same server as Asterisk, there is nothing to set up. On a **separate server**, `[recordings]`
in `config.ini` tells where to take the files:

| `source` | What it is | Also set |
| --- | --- | --- |
| `/mnt/recordings` | a directory of the agent's server, such as a mounted network share | |
| `https://pbx.local/monitor` | a web server that gives out the files, `http` or `https` | `username`, `password` |
| `sftp://user@pbx.local` | SSH access to the PBX | `key` |

`source` stands for the directory `pbx_dir` of the PBX, `/var/spool/asterisk/monitor` unless you change it. Files
outside it are not sent, so for voicemail share `/var/spool/asterisk` as a whole and set `pbx_dir` to it. An `sftp`
address without a directory has the same paths as the PBX and needs no `pbx_dir`.

`sftp` uses the OpenSSH client of the agent's server. The private key has no passphrase, belongs to the user `asterisk`
and is closed to others:
`install -o asterisk -g asterisk -m 600 id_ed25519 /etc/twenty-agent/key`.

## Click-to-call

A member clicks a number, their own phone rings, and the PBX calls the client once they have picked up. The numbers are

- on the **Asterisk** page of the left menu: any number typed by hand, and the numbers of the latest calls;
- on the **Phone calls** tab of a person;
- in the side panel that the command **Call by phone** opens for a selected person.

The phone field of Twenty itself still opens the program that the member's computer has for `tel:` links.

The phone that rings is the first extension of the member in the settings. It must be a PJSIP or SIP phone. It shows the
client's number as the caller's name. The PBX handles the call as if the member had dialed by hand: with the outgoing
number, the routes and the recording rules of that extension. If the member does not pick up within 20 seconds, the
client is not called.

Twenty must reach the agent, so click-to-call needs one open port:

1. Choose a port in `config.ini` and restart the agent:

   ```ini
   [http]
   listen = :8443
   cert = /etc/twenty-agent/cert.pem
   key = /etc/twenty-agent/key.pem
   ```

   With a certificate the agent answers over `https`. A renewed certificate needs no restart; the user `asterisk` must
   be able to read both files. Leave `cert` and `key` empty [behind a web server](#behind-a-web-server) that has its own
   certificate, or when Twenty is in the same local network.

2. If the agent is behind a router, forward the port to it. Where possible, let in only the address of your Twenty.
3. Enter the address, such as `https://pbx.example.com:8443`, in the settings of the app under **Click-to-call** and
   press **Save**. The page tells whether Twenty reaches the agent and whether the agent may place calls.
4. On the same page choose how the PBX expects the number: `+77012345678`, `77012345678`, or `87012345678` as dialed
   inside the country from the **Calls** section.

The agent accepts only requests signed with the secret, each one once and within 5 minutes. It dials only digits, so
service codes such as `*98` cannot be started from Twenty.

### Behind a web server

When the PBX already has a web server with a certificate, the agent needs no certificate and no open port of its own. Let
it listen only on the server itself, on any free port, and restart it:

```ini
[http]
listen = 127.0.0.1:8020
cert =
key =
```

Give it a path in the `server` block of nginx that listens on 443. Both slashes at the ends are needed:

```nginx
location /twenty-agent/ {
    proxy_pass http://127.0.0.1:8020/;
}
```

Check and load the settings with `nginx -t && systemctl reload nginx`. The address for Twenty is then
`https://pbx.example.com/twenty-agent`.

## Build it yourself

Needs Go 1.25 or later:

```bash
CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o twenty-agent .
```
