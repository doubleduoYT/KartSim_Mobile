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

# From the KartSim Mobile checkout; install the pinned upstream dependencies first
(cd /absolute/local/path/KartSim-upstream/client && npm ci --no-audit --no-fund)
./tools/build-local-client.sh /absolute/local/path/KartSim-upstream

# KartSim Mobile checkout, from android
./gradlew -PlocalServer=/absolute/local/path/kartsim-local-arm64 :game:assembleDebug
adb install -r game/build/outputs/apk/debug/game-debug.apk
```

Use this build script when replacing an earlier local client. A plain upstream
`npm run build` defaults to port 8787 for account requests, while the Android
backend chooses a port per installation. The script selects the page's own
origin at runtime without changing the upstream source.

The APK contains the ARM64 executable and the Android shell. The original
client build and mirror are supplied as local companion files. After the
first app launch creates its external files directory, copy the contents of
upstream `client/dist` there as `client/`. Materialize the symlink targets
when copying. The app expects `index.html`, the built modules under
`assets/` and the mirror paths beside them. LFS pointer files are placeholders
and cannot be played. For a locally connected test device:

```sh
# From pinned upstream client/
dest=/sdcard/Android/data/com.hgsoft.kartsim.androidport/files/client
adb shell mkdir -p "$dest"
tar -C dist -chf - . | adb shell -T "tar -xf - -C '$dest'"
adb shell am start -n com.hgsoft.kartsim.androidport/mobile.kartsim.game.GameActivity
```

The app restarts a dead server when the Activity is recreated. The server
lives across Activity recreation, holds the backend save lock, and
stores saves under app-internal storage. If the Android process exits, the launcher pipe closes and the backend drains requests before releasing the save lock. It authenticates its loopback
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

## Import from the Android app

Prepare the local same-origin build as shown above. After acquiring the full
licensed resource set, write its checksum manifest from the KartSim Mobile
checkout. Keep the resulting files on your own device.

```sh
python3 tools/prepare-client-import.py /absolute/local/path/KartSim-upstream/client/dist
# Optional ZIP. The archive may contain the prepared client under a single wrapper.
(cd /absolute/local/path/KartSim-upstream/client/dist && zip -r -0 /absolute/local/path/KartSim-client.zip .)
```

On first launch, choose **Import game ZIP** or **Import game folder** in
KartSim Mobile and select the ZIP or the prepared `dist` folder. Use storage
that supports files larger than 4 GiB for a full ZIP. Allow enough free space
for the source, the staged copy and any existing installation. The app shows
copied bytes, verifies the package checksum list and checks the packs listed
by the resource index. Package checksums detect corruption relative to the
prepared files. Resource permissions and provenance come from how you
acquired them.

In the game, use Android Back and select **Manage game files** to replace
the installed client. If loading or verification fails, choose the files
again. The previous client is kept until the replacement is verified.
The server save directory is separate from the installed client.

## On-device checks

On an ARM64 phone, confirm the ABI, OS and WebView version. Start in airplane
mode and register a throwaway local account. Enter practice time attack,
complete a race, then restart the app and check the record. Test multitouch,
suspend/resume, re-login after a port change and disconnecting a controller.
A desktop client build and APK signature check do not establish Android
runtime compatibility.

[contract]: https://github.com/doubleduoYT/KartSim_Mobile/issues/1#issuecomment-7454816320

## Integration candidate v0.1.1-alpha

This candidate combines CLI-001 3a1c7e5f6b4e78e322d81d3a1e2797d86cacf09e and SRV-001 87d78add13de4610ebfdf762ef3b20d59e507bad (including fresh-save-directory fix). Package is com.hgsoft.kartsim.androidport, version code 2. Public test artifacts must contain no upstream assets. For authorized local-only builds, the optional -PbundledClient property takes a directory containing client/index.html; assets are stored uncompressed and underscore-prefixed directories retained. Do not publish such builds. The Android launcher reports sanitized startup exit codes without logging backend stderr or launch keys. Existing release-signed builds cannot be updated by a different debug signing key; use a disposable test installation or owner signing key. Device execution remains a release gate. Test clean install, clear-data only on a disposable profile, first launch, offline login/race, restart and persistence. No test result is implied by this integration.
