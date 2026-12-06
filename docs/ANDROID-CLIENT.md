# Android client feasibility (CLI-001)

## Upstream findings

The local checkout was pinned to `ca6a07c4fe339ae5a246e22d3d402529b46de387`.
The client README requires Node 24. The lockfile specifies Vite 8.3.2 and the
client uses Three.js 0.178 with WebGL. Vite targets ES2022 and builds two HTML
entries. The dev server serves the resource mirror and provides network
routing for local multiplayer. The normal production script creates links
back to the mirror and precompresses output. APK packaging needs an explicit
asset layout and URL mapping that work without these host-side paths.

The public checkout contains generated compatibility modules. Regenerating
them requires recovered release files absent from this checkout. The mirror
containers in this checkout are Git LFS pointers. An offline build needs an
authorized source and content path for one vehicle and one course before a
real race can be tested. See [provenance](UPSTREAM.md).

Upstream already has touch layout, keyboard and gamepad action handling, with
action edges feeding the driving accumulator. If integration becomes
permitted, adapt Android events at that input boundary. Preserve action
press/release semantics and explicitly cancel held actions when Android
pauses, changes focus, or captures a system gesture. The upstream input
documentation notes that some race modes can retain an action after a lost
release, so exercise that case in time attack.

## Reproducible ARM64 debug build plan

1. The shell is in `android/`. Use a full JDK 17, the checked-in Gradle 8.9
   wrapper, Android Gradle Plugin 8.7.3, SDK platform 35, Build Tools 35.0.0
   and AndroidX WebKit 1.12.1. The probe targets API 35 and supports API 26
   and newer. Record the exact JDK patch, WebView provider/version and
   device model when reporting device results.
2. The application packages the original probe using `WebViewAssetLoader`
   at `https://appassets.androidplatform.net/assets/input/index.html`.
   It declares no INTERNET permission, blocks destinations outside the
   packaged probe, requests sensor landscape and applies window insets.
3. Run these commands from the checkout. The shell has no native libraries
   and its APK is ABI-independent. If a later backend packages a native
   component, pin the NDK version and check `lib/arm64-v8a/` in the APK.

   ```sh
   sdkmanager "platform-tools" "platforms;android-35" "build-tools;35.0.0"
   cd android
   ./gradlew --no-daemon :app:assembleDebug :app:lintDebug
   adb shell getprop ro.product.cpu.abilist
   adb shell dumpsys webviewupdate
   adb install -r app/build/outputs/apk/debug/app-debug.apk
   ```

4. On physical ARM64 hardware, enable airplane mode before first launch.
   Check local startup, landscape/cutout layout, simultaneous touch, gesture
   cancellation, app background/resume and Bluetooth or USB gamepad mapping
   and disconnect. If WebView cannot expose a controller correctly, test a
   native key/motion adapter scoped to the foreground activity. Record exact
   device, OS, WebView, controller and test results.
5. Once the permitted race build exists, test WebGL2 initialization and
   context recovery. Record frame times (median and 95th percentile), app
   memory before and during repeated races, loading time and thermal
   behavior. Start with one course, cap render pixel ratio if GPU-bound and
   measure decompression/texture peaks separately from APK size. Finish,
   restart the app and verify local record persistence in airplane mode.

### Offline session boundary

The asset-only shell hosts the input probe. For the pinned upstream client,
same-origin loopback is the first integration candidate from [SRV-001][srv].
The production client rejects an HTTPS page configured with an HTTP backend.
Serving the permitted client files, config and API from the same loopback
origin avoids that mismatch. The minimum observed practice-mode contract
covers local registration/login, account and inventory reads, onboarding,
idempotent race settlement and ranking. It has no separate race start call.

For an executable packaging spike, launch the service before navigating,
read its readiness notification with a timeout and validate that it announces
a numeric port on `127.0.0.1`. Keep the service lifecycle independent of
Activity recreation and restore the WebView session when the origin changes.
An Android-packaged executable and a JNI-hosted service both need physical
ARM64 validation. A direct in-process API for the existing client requires
changes to its account and settlement transport. The current APK contains
the input probe only.

### Same-origin browser integration check

On x86_64, build the original service at SRV-001 commit
`7eb02f9d3d4511a16da83ae2bd16f8be3b5b3e91` and launch it against a new
temporary save directory and the original input page from this repository.

```sh
# From server-local in a separate SRV-001 checkout
go build -o /tmp/kartsim-local ./cmd/kartsim-local
work=$(mktemp -d)
/tmp/kartsim-local -listen 127.0.0.1:0 -data "$work" -web /path/to/KartSim_Mobile/prototypes/input
```

Open the printed origin in Chromium. In the page context, use relative
requests to read auth config, register a throwaway local account, perform
starter onboarding, submit a synthetic practice result, retry the same
request ID, and look up the result. Stop and restart the service with the
same save directory and a different assigned port. Sign in to the same
local account from the new page and repeat the account, ranking and retry
checks.

This check passed in headless Chromium 156 with Go 1.26.0. After the port
changed, the new page could not read the test token stored in localStorage
at the old origin. Signing in again recovered onboarding, the synthetic
95,123 ms practice record and the original settlement response. The
pinned client also stores its remembered token in localStorage. Plan for
re-authentication when binding a new port and test it with the actual
client before finalizing the recovery flow.

A follow-up on SRV-001 commit `bdf3f38941886a34379500e70c2156c909a799ad`
used the same browser and save directory with an explicit port on restart.
The browser kept its token and could read the saved record without signing
in again. A separate process listening on the expected port caused the
service to exit with status 1 before emitting readiness. The harness made
no request to the competing listener. When restarted on a different port,
re-authentication recovered the same result as before.

For the Android integration, persist a preferred port per installation
and attempt to reuse it. Require a readiness origin that matches the
requested address and a successful health check before navigation. On
conflict, launch a new service on a free loopback port and save the new
port only after readiness and health checks pass. Tell the user when this
requires signing in again. Browser-side preferences, ghosts and cached
resources can remain associated with the old origin even though the
server retains records. The browser checks used the original input
diagnostic and synthetic API payloads. Android execution and an actual
race finish remain pending.

[srv]: https://github.com/doubleduoYT/KartSim_Mobile/pull/6

## Input prototype and checks

`prototypes/input/` has no runtime dependencies. It reads pointers by ID,
combines held actions with the first standard-mapped gamepad, and displays
the resulting control state. Steering is digital with an axis dead zone.
This is a diagnostic input page.

```sh
node --test prototypes/input/input.test.mjs
python -m http.server 8179 --bind 127.0.0.1 --directory prototypes/input
```

Open `http://127.0.0.1:8179/` locally. Hold Left and Accelerate simultaneously
and release each. Check the state after backgrounding. For a controller, the
probe reads the left stick or D-pad, trigger buttons and the bottom face
button through the standard mapping.

- **Passed on x86_64 host:** Node 24.22.3, all 3 state tests, including simulated
  gamepad readings. Headless Chromium 156 via DevTools touch injection,
  360 × 800 and 800 × 360. Both orientations fit horizontally, simultaneous
  touches activated steering and acceleration, and cancel and release cleared
  state. Observed page requests stayed on its loopback origin.
- **Passed locally for upstream:** From the pinned checkout's `client/`,
  `npm ci --no-audit --no-fund`, `npm run typecheck` and `npm run build` all
  exited successfully with Node 24.22.3. Vite warned about chunks over 500 kB.
  The largest minified JS chunk was about 4 MB, a startup profiling target.
  The build linked the local mirror with LFS pointers, so it establishes
  buildability only. No upstream gameplay or full parity suite was run.
- **Passed on x86_64 host:** With Temurin JDK 17.0.21.1, the wrapper ran
  `./gradlew --no-daemon :app:assembleDebug :app:lintDebug` successfully.
  APK signature verification passed. Package inspection found no INTERNET
  permission and no native libraries. Its three assets matched the original
  probe files byte for byte. Synthetic browser pause/resume events cleared
  held input and allowed new touches in both tested viewport sizes.
- **Pending:** APK installation and launch, physical touch/gamepad,
  WebGL2/GPU, memory and thermals, offline race, app restart and persistence.
