# v0.2.0-alpha development

The v0.2.1-alpha test APK keeps the v0.1.1 loopback backend as the
default and includes the experimental Android ARM64 JNI backend. Install
your locally built client using the [import instructions](LOCAL-GAME-BUILD.md#import-from-the-android-app).

## Try the in-app backend

In the running game, use Android Back and choose **Try in-app backend**.
This option appears when a locally imported client is installed and the
WebView supports document-start scripts and message listeners. Select
**Use local server** to return to loopback. Startup or page-load failures
in in-app mode also return to loopback.

The in-app backend dispatches API messages without binding a port. It
drains the loopback process before opening the same save directory. The
writer lock and save format are shared. The WebView origin is separate.
Sign in with the same local account to access server-side records. Web
preferences, ghost files, map drafts and caches remain on their respective
origins. Changing modes does not delete those origins.

Static files stream from the installed client with single-range 206 or
416 responses. API requests use the same-origin, main-frame message bridge.
WebSockets are closed locally and service-worker registration is disabled
in in-app mode. Online socket features and service-worker caching are
unavailable in this mode. Physical WebView compatibility, complete race
validation, and long-session measurements are pending.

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
