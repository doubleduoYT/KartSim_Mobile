# server-local

Newly written, dependency-free (Go standard library only) offline data service for KartSim Mobile.
It implements the subset of the KartSim data-service HTTP contract needed for single-player
practice time attack and refuses to listen on anything but loopback. Design, threat model and
test evidence: [`../docs/SRV-001-offline-backend.md`](../docs/SRV-001-offline-backend.md).

Contains no upstream KartSim code, assets or extracted game data.

```sh
go test -race ./...
go run ./cmd/kartsim-local -data ./.local-data            # prints KARTSIM_LOCAL_ORIGIN=http://127.0.0.1:NNNNN
CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build -trimpath -ldflags="-s -w" ./cmd/kartsim-local
```

Flags: `-listen` (loopback only, default `127.0.0.1:0`), `-data` (save directory, required),
`-web` (serve a locally built client same-origin), `-allow-origin` (extra CORS origin, repeatable),
`-tracks` / `-levels` (optional game data from the user's own local copy; never committed).

Single writer: the save directory is locked (`flock` on `save.json.lock`) while the process runs.
A second instance on the same `-data` exits with code **3** and prints no `KARTSIM_LOCAL_ORIGIN`
line; the lock is released after in-flight requests drain on SIGTERM, and by the kernel if the
process is killed.

Status: builds for android/arm64; **not yet executed on an ARM64 device**.
