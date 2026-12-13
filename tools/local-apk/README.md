# Local game APK (owner-local only)

`stage_client.py` stages a locally built upstream client so the Android `:game`
module can pack it into `assets/client/` of a **local, never-distributed** APK.
See `docs/SRV-001-offline-backend.md` §12 for the size limits, the pack
selection and the verification so far. The staged files, the pack list and the APK
contain upstream material (LIC-001) and must not be committed or shared.
