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

Status: builds for android/arm64; **not yet executed on an ARM64 device**.
