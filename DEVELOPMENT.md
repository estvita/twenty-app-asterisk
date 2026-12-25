# Development

- `src/`: the Twenty app. `src/logic-functions` receives the signed messages of the agent and asks it to dial,
  `src/front-components` are the settings page and the call list, `src/lib` is everything they share.
- `agent/`: the agent, in Go with the standard library only. Its guide is [agent/README.md](agent/README.md).
- `README.md` is also the About page of the app in the Twenty marketplace, which shows plain markdown only: no images,
  no HTML.

## The protocol between the agent and the app

Requests are JSON with two headers: `x-asterisk-timestamp`, in seconds, and `x-asterisk-signature`,
`sha256=` and the HMAC-SHA256 of `<timestamp>.<path>.<body>` with the secret as the key. A request is good for 5 minutes.
`src/lib/signature.ts` and `agent/internal/twenty` check the same example in their tests.

| Direction | Path | What it does |
| --- | --- | --- |
| agent → Twenty | `/asterisk/calls` | saves a finished call |
| agent → Twenty | `/asterisk/recordings` | gives an address for the file, then attaches the uploaded file |
| agent → Twenty | `/asterisk/contexts` | takes the found contexts, answers with the chosen ones |
| Twenty → agent | `/dial` | rings the phone of the member, then calls the number |
| Twenty → agent | `/check` | tells whether the agent may place calls |

Users update the app and the agent at different times: a new version of one must work with the previous version of the
other.

## The agent

```bash
cd agent && gofmt -l . && go vet ./... && go test -race ./...
```

`agent/internal/calls/testdata` holds recorded AMI sessions with replaced numbers. The call rules must keep passing on
them.

## The app

Needs Node.js from `.nvmrc`, Corepack and the `twenty` command line: `npm install -g twenty@2.75.0`.

```bash
yarn install
yarn lint && yarn typecheck && yarn test:unit
```

The integration test installs the app, sends signed calls and a recording, checks the records and removes everything it
made. An app that was installed before stays, with its settings. The secret is replaced: pass the current one in
`ASTERISK_SECRET` to keep it. Run the test on a test Twenty only:

```bash
TWENTY_API_URL=http://localhost:2021 TWENTY_API_KEY=<key> yarn test
```

## Release

1. Set the version in `package.json`, describe the changes in `CHANGELOG.md`, commit and push to `main`; CI must pass.
2. Push the tag: `git tag v0.1.1 && git push origin v0.1.1`.

The tag starts two workflows: `publish.yml` publishes the app to npm through npm Trusted Publishing, `agent.yml` builds
the agent and attaches it to the GitHub release. Twenty servers load the new version from npm within an hour.
