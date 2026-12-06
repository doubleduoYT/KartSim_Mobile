# CLI-001 stable port checkpoint

https://github.com/doubleduoYT/KartSim_Mobile/issues/1#issuecomment-7454558865

PR #5 · codex/android-client → develop · base 1ccbc8a92ddb69e3a34724aed5018f9f0ef1707c · head 4a3c21ceaf428a49704a6ca5a09e1a6ec8ebc957. `node /workspace/scratch/kartsim-integrate/fixed-port.mjs` passed with headless Chromium 156 and Go 1.26.0 on PR #6 bdf3f389. The same port preserved the browser token and authenticated access to a previously saved synthetic result. A competing listener caused the backend to exit 1 without readiness; the harness sent it no HTTP requests. A new port required local sign-in and recovered the record. PR #5 documents preferred-port reuse, readiness/health verification and the rebind case. This is desktop integration evidence; APK unchanged, no connected ADB device, actual finish and Android runtime unverified. Next: run the port/lifecycle checks on a physical ARM64 device as part of the Android service integration.
