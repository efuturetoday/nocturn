# The companion app

This is the second device — the reason Nocturn's approvals mean anything.

An assistant that asks for permission *in the conversation* asks in the same place a prompt
injection already sits. The injection can answer. So the decision is moved somewhere it cannot
reach: a paired phone, over an authenticated connection, out of band. That is what this app is for,
and everything else it does is secondary to it.

Angular 22 + Capacitor, targeting iOS. It speaks the same WebSocket protocol as the terminal — one
connection per device carrying chat, agents, approvals and reminders as tagged JSON — so it needs no
endpoint of its own and no second token.

## What it does

| Feature | |
|---|---|
| `approvals` | the point: an ask, what it would reach, approve or deny. First answer wins across devices |
| `pair` · `joins` | pairing by code, and approving another device's join request |
| `chat` · `chats` | conversations, streamed token by token, shared across every device |
| `agents` | the scheduled agents in a workspace, and firing one by hand |
| `discover` | finding a daemon on the LAN over mDNS |
| `home` · `tabs` · `settings` | navigation, workspace selection, connection |

A push notification carries **no authority**. It is a wake signal and nothing else — the decision
travels back over the authenticated WebSocket, never in the notification, so a push that arrives
twice or is replayed cannot approve anything.

## Running it

```bash
npm install
npm start                       # http://localhost:4200, against a daemon on the LAN
npm run build                   # production bundle into dist/
npx cap sync ios                # copy the build into the Xcode project
npx cap open ios                # then build and run from Xcode
```

Point it at a daemon started with `nocturn serve`. On a first run the app asks the daemon to pair,
and the daemon prints the code to confirm.

Push requires an account with the platform's push service (see `.env.example`):

- iOS: an Apple Developer account and the four `NOCTURN_APNS_*` variables on the daemon side.
- Android: a Firebase project. Put its `google-services.json` in `android/app/` before building (it is
  gitignored; a release build writes it from the `GOOGLE_SERVICES_JSON` secret), and give the daemon
  a service account key of the same project as `NOCTURN_FCM_CREDENTIALS`. Without the file Gradle
  skips the Firebase plugin and the APK simply registers no token.

Without them everything still works over the LAN — you just do not get woken for an approval while
the app is closed.

Never put `server.url` in `capacitor.config.ts`. It points the webview at a dev server, which is
convenient on the LAN and fatal in a shipped build — the install would reach for a machine that is
not on that network. `cap sync` bakes it into `ios/App/App/capacitor.config.json`, which is
gitignored, so a committed one is invisible until a tester sees a blank screen. Release signs against
`AppRelease.entitlements` (`aps-environment: production`), Debug against `App.entitlements`
(`development`); the daemon picks the matching APNs host from `NOCTURN_APNS_PRODUCTION`.

## Releasing

A merged release-please pull request tags `mobile-v*`, and `.github/workflows/_release-ios.yml`
archives the app signed, uploads it to TestFlight, sets "What to Test" from `mobile/CHANGELOG.md` and
submits it to the external beta group. Nothing here is done by hand — see that workflow's header for
the credentials it needs.

## Demo mode

App Review cannot reach a daemon — it runs on the user's own machine, and there is no account to
hand over instead. So the app carries one: tap "Look around with sample data" on the first screen
(or enter `demo` as the host under "Enter address"), and `ConnectionService` opens the in-app
`DemoSocket` rather than a WebSocket.

It is a scripted **daemon**, not a mock UI (`src/app/core/demo/`): it answers the same commands with
the same events, the app's own reducers render it, and its test folds the scripted turn through the
real `chat-model`. So it cannot show a screen the app could not produce, and a protocol change
breaks its test rather than the demo quietly. The turn parks at an approval and resumes on the allow
or the deny branch, which is the whole point of the app and therefore the whole point of the demo.

## Where things live

```
src/app/core/protocol   the wire types, mirrored from internal/serve
src/app/core/services   the connection, and the state hanging off it
src/app/core/demo       the scripted daemon behind `demo`, and the socket that fronts it
src/app/core/guards     routes that need a paired, connected daemon
src/app/features/…      one folder per feature above
src/theme/              the palette and the design tokens, in numbered layers
```

The protocol is the contract. When a message changes in `internal/serve`, it changes here too, and
`internal/serve/*_wire_test.go` is what pins the shape on the Go side.
