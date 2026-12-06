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

1. Create a minimal Android application with JDK 17, Gradle wrapper 8.9,
   Android Gradle Plugin 8.7.3, SDK platform 35, Build Tools 35.0.0 and
   AndroidX WebKit 1.12.1 as the initial pinned toolchain. Use API 35 for
   compile and target SDK and API 26 as the initial minimum for the probe.
   Record the exact JDK patch, Android WebView provider/version and device
   model in the test report. Commit the wrapper and dependency locks with
   the Android implementation.
2. Package the original input probe as assets and load its HTML via
   `WebViewAssetLoader` at
   `https://appassets.androidplatform.net/assets/input/index.html`.
   Allow navigation only to the local asset origin in this shell. Disable
   file/content URL access and mixed content. Keep the asset-only variant
   without the Android INTERNET permission. Request sensor landscape and
   account for system bars, cutouts and Android window insets. Verify asset
   MIME types for ES modules and handle Android lifecycle transitions.
3. In the future shell, from its Gradle root run the commands below. The
   HTML/JavaScript and Java/Kotlin shell are ABI-independent. If a later
   backend adds native libraries, lock its NDK version and check that all
   required libraries are packaged for `arm64-v8a`.

   ```sh
   sdkmanager "platform-tools" "platforms;android-35" "build-tools;35.0.0"
   ./gradlew --no-daemon :app:assembleDebug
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

The standalone input page can run inside the asset-only shell. For a first
time-attack slice, evaluate an app-private service interface for race start,
finish, record lookup and restart recovery with Claude (#4). It can use
app-private storage and avoids opening a listener. A permitted client that
needs its existing HTTP/WS contract may need an explicit loopback transport.
Test that variant independently for WebView secure-origin behavior, Android
network policy, per-session capability checks, origin validation and
foreground/background lifecycle. Keep it bound to loopback and verify
there are no third-party requests. No transport choice has been validated on
Android.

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
- **Pending:** Android shell, APK build/install, physical touch/gamepad,
  WebGL2/GPU, memory and thermals, offline race, app restart and persistence.
