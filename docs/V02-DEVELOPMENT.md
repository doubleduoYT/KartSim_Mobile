# v0.2.0-alpha development

The Android test APK uses the v0.1.1 loopback app and in-app ZIP/folder importer
while the portless transport is being developed.

## Portless backend boundary

`server-local/internal/embedded` dispatches API requests directly to the same
Go handler used by the loopback process. It opens the same `local-saves/save.json`
store and takes the same writer lock. The Linux shared-library entry point is
`server-local/cmd/kartsim-mobile`. Android integration must bind the exact
appassets origin and main frame in WebView before calling it.

The transport limits concurrent calls and message sizes and accepts only
relative API paths. It has no asset or WebSocket interface. JNI, document-start
bridge, intercepted asset Range responses, WebSocket handling and origin-scoped
WebView storage migration still need implementation and verification. The
existing Android resource installer and loopback backend remain available.

## Existing bundled APK

The v0.1.0-alpha bundled release asset has 253 ZIP entries. HTTP range inspection
found 243 stored files under `assets/client/`, including 81 p3553 entries, and one
ARM64 backend executable. Its `__p3553/resources` SHA-256 matches the pinned
upstream checkout. The counts agree with the SRV-001 packaging report, which
describes capturing the packs read during Village Highway practice and using
upstream LFS resources. This was a partial archive inspection. It did not
verify the whole APK signature or every bundled file. LIC-001 has no documented
redistribution permission for the source and assets.

## Local signing

The existing Bundled APK declares a v2 signer certificate with subject
`C=KR, O=HGSoft, CN=HGSoft` and SHA-256
`2ff8dcd66428e7045bbf7827b7765739424fe3161f5648bdf99239f1810339ff`.
The small resource-free v0.1.0 APK used a debug signer. The owner can use the
matching HGSoft keystore on their own computer with Android Build Tools 35.0.0.

```sh
export KARTSIM_KEY_ALIAS='your-key-alias'
tools/sign-local-apk.sh /path/to/game-debug.apk /private/path/hgsoft.jks /path/to/game-signed.apk
```

Enter passwords at the apksigner prompt. The helper checks the package ID,
verifies the output signature and publishes the output only if the signer
matches the bundled build. Keep the keystore outside the repository.
