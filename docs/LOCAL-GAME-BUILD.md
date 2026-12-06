# Local ARM64 game build

The opt-in Android game shell runs the original `server-local` backend and
serves a locally acquired KartSim web build from the same loopback origin.
The existing `:app` module remains the input probe. Keep upstream code,
generated bundles, and resources in a separate local checkout. LIC-001
covers redistribution.

## Build and install

Build the SRV-001 server with support for the launch-proof contract described
in [the coordination issue][contract], using Go 1.26. Build the pinned
upstream web client with its authorized LFS payloads present. Run these in
their respective checkouts:

```sh
# Backend checkout, from server-local
CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build -trimpath -ldflags='-s -w' \
  -o /absolute/local/path/kartsim-local-arm64 ./cmd/kartsim-local

# Pinned upstream checkout, from client
npm ci --no-audit --no-fund
npm run build

# KartSim Mobile checkout, from android
./gradlew -PlocalServer=/absolute/local/path/kartsim-local-arm64 :game:assembleDebug
adb install -r game/build/outputs/apk/debug/game-debug.apk
```

The APK contains the ARM64 executable and the Android shell. The original
client build and mirror are supplied as local companion files. After the
first app launch creates its external files directory, copy the contents of
upstream `client/dist` there as `client/`. Materialize the symlink targets
when copying. The app expects `index.html`, the built modules under
`assets/` and the mirror paths beside them. LFS pointer files are placeholders
and cannot be played. For a locally connected test device:

```sh
# From pinned upstream client/
dest=/sdcard/Android/data/mobile.kartsim.game.local/files/client
adb shell mkdir -p "$dest"
tar -C dist -chf - . | adb shell -T "tar -xf - -C '$dest'"
adb shell am start -n mobile.kartsim.game.local/mobile.kartsim.game.GameActivity
```

The app restarts a dead server when the Activity is recreated. The server
lives across Activity recreation, holds the backend save lock, and
stores saves under app-internal storage. It authenticates its loopback
origin before navigation, persists the preferred port, and reports when
a collision forces a new port and sign-in. The asset-only probe retains
its no-network manifest. WebView's request callback cannot observe every
subresource redirect or WebSocket handshake, so test actual network
activity on the device in airplane mode.

## Local build evidence

The pinned upstream client passed `npm run typecheck` and `npm run build`
with Node 24.22.3 and verified LFS payloads in the local checkout. The local
client directory including its runtime mirror was approximately 4.5 GiB.
The ARM64 debug APK built with Temurin 17.0.21.1, passed signature verification,
and contained the packaged server under `lib/arm64-v8a/`. Android lint reported
zero errors and four warnings. The APK contains no upstream files.

For this build, the server was built from SRV-001 `1756617` plus a local
implementation of the proposed launch proof while the backend PR is in
progress. Host execution confirmed the readiness line and HMAC health
response. Use the final backend implementation to reproduce the package
once the contract lands. ARM64 execution and APK installation have not
been tested. The desktop smoke reached the resource loading and account
connection screens, then timed out waiting for the login form. It did not
establish login or playability for this specific launcher/backend build.

## On-device checks

On an ARM64 phone, confirm the ABI, OS and WebView version. Start in airplane
mode and register a throwaway local account. Enter practice time attack,
complete a race, then restart the app and check the record. Test multitouch,
suspend/resume, re-login after a port change and disconnecting a controller.
A desktop client build and APK signature check do not establish Android
runtime compatibility.

[contract]: https://github.com/doubleduoYT/KartSim_Mobile/issues/1#issuecomment-7454816320
