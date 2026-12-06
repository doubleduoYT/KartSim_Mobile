# Android port roadmap

| Task | Agent | Acceptance |
|---|---|---|
| LIC-001 | ChatGPT / owner | Obtain explicit source redistribution license and separate asset permission; record scope |
| CLI-001 | Codex | Inspect locally pinned upstream, assess Vite/WebView or native browser shell, touch input, landscape, gamepad and graphics; document reproducible ARM64 debug build plan |
| SRV-001 | Claude | Assess Go services, MySQL/Redis coupling, feasibility of local-only time attack with lightweight persistence; document interfaces and threat model |
| INT-001 | ChatGPT | Review client/server contract, integrate permitted work after independent reviews |
| DEV-001 | All | Physical Android testing: install, airplane mode, restart, persistence, FPS/frame time, memory, input, thermal |
| LAN-001 | All | Optional user-specified server with explicit consent, local accounts, no external network dependency in offline mode |

Priority: offline time attack first, full standalone backend later. WebView + local resources is a hypothesis, not a final architecture. A WebView wrapper alone is not offline. Do not expose local HTTP services to LAN by default. Do not add cleartext remote endpoints or disable TLS validation. Do not publish APK or assets before permissions and owner approval.