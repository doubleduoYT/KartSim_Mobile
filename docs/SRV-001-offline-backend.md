# SRV-001 — 오프라인 백엔드 / 로컬 저장소 타당성 조사

- 담당: claude · 이슈: #4 · 허브: #1
- 브랜치: `claude/offline-backend` (base: develop `1ccbc8a`)
- 분석 대상 upstream: `kbl13350/KartSim` @ `ca6a07c4fe339ae5a246e22d3d402529b46de387` (LFS 없이, 이 저장소 밖 세션 임시 디렉터리에 체크아웃)
- 이 문서와 `server-local/`에는 upstream 코드·에셋·추출 데이터가 들어 있지 않습니다. 요청/응답 형태는 upstream 문서와 로컬에서 실행한 upstream 서버의 응답 **키 이름**으로만 확인했습니다.

## 1. 결론 요약

| 질문 | 답 | 근거 |
|---|---|---|
| upstream `kart-data`를 폰에서 그대로 돌릴 수 있나? | **사실상 불가** | MySQL 8.4가 필수(전용 SQL 다수, `utf8mb4_0900_as_ci` 콜레이션). Android용 MySQL 8.4 없음 |
| Redis가 필수인가? | **아니오** | Redis 없이 기동 실측: 약 15초 대기 후 "MySQL-only caches" 모드, 멀티플레이 엔드포인트만 503 |
| Go 서비스가 android/arm64로 빌드되나? | **예, 단 우회 필요** | `GOOS=android`는 `github.com/wlynxg/anet`(pion 의존) linkname 오류. `-ldflags=-checklinkname=0` 또는 `GOOS=linux` 정적 빌드로 성공 |
| 클라이언트에 오프라인/게스트 경로가 있나? | **없음** | `client/src/account/login-gate.ts`: "There is no guest or offline path". 데이터 서비스 연결이 필수 |
| 오프라인 타임어택 최소 백엔드는 가능한가? | **가능(데스크톱 검증)** | 새로 작성한 `server-local`이 upstream 클라이언트 자체 계정/결산 코드로 10/10 상호운용 통과, 실제 빌드+리소스로 로그인→로비→타임어택 레이스 시작까지 외부 요청 0건 (§11), 1줄 테스트 훅 빌드로 완주→결산 200→재시작 후 기록 유지 (§11.1). Android 기기·ARM64 실행은 미검증 |

**권장안:** upstream 서버 이식(MySQL→SQLite 포팅) 대신, 필요한 HTTP 계약만 구현하는 **독자 작성 로컬 데이터 서비스(`server-local`)** 를 앱 안에서 **127.0.0.1 루프백 전용**으로 띄우고, **클라이언트 정적 파일도 같은 루프백 origin에서 서빙(same-origin)** 하는 구조.

## 2. Upstream 의존성 맵 (실측 포함)

| 구성요소 | 역할 | 오프라인 타임어택에 필요? | 비고 |
|---|---|---|---|
| `kart-data` (Go) | 계정, 경제, 인벤토리, 타임어택 결산·랭킹, 관리자 UI, 대기실 | **계약만 필요** | stripped android/arm64 바이너리 131 MB (관리자 UI·게임 데이터 `go:embed`) |
| MySQL 8.4 | 유일한 영속 저장소 (스키마 v27, 69개 `CREATE TABLE`) | 대체 필요 | `ON DUPLICATE KEY` 48회, `FOR UPDATE` 38회, `GET_LOCK` 8회, `INSERT IGNORE` 7회 — SQLite 포팅은 대규모 |
| Redis 7 | 캐시, 온라인 닉네임, 노드 등록, 레이트리밋 | 불필요 | 없으면 MySQL-only 폴백 (실측) |
| `kart-game` (Go) | 멀티플레이 방/레이스, WebSocket/WebRTC, anticheat wasm | 불필요 | android/arm64 빌드 18.6 MB (우회 플래그 필요) |
| `internal/data/**/*.json` (`go:embed`) | 카탈로그, 레벨표, 트랙표, 미션 등 | 일부 필요 | **원본 게임 리소스에서 추출한 데이터** → LIC-001 대상. 저장소에 넣지 않고 사용자 로컬 사본에서 런타임 로드하도록 설계 |
| `mirror/p3553` (LFS, ~3.49 GiB) | 게임 리소스 | 필수(클라이언트) | 이번 작업에서 받지 않음 |

### 실측 수치 (x86_64 컨테이너, 참고용)

| 항목 | 값 |
|---|---|
| upstream `kart-data` RSS (기동 직후) | 약 49 MB |
| MySQL 8.4 컨테이너 메모리 | 약 425–458 MB |
| `server-local` RSS (회원가입·결산 후) | 약 9 MB |
| `server-local` android/arm64 stripped 바이너리 | 6.7 MB (외부 의존성 0, 표준 라이브러리만) |

## 3. 클라이언트 쪽 제약 (정적 분석 + 실행 검증)

1. **로그인 게이트 필수**: 시작 시 `GET /multiplayer/auth/config` → 로그인/회원가입 → `GET /api/account` + `GET /api/inventory`. 오프라인이라도 로컬 계정이 있어야 함. (`server-local`이 로컬 계정 제공)
2. **origin 검사**: `fetchAuthConfig`는 응답 `backendOrigin`이 설정값과 같거나, 페이지와 백엔드가 같은 origin이면서 `null`일 것을 요구. `server-local`은 항상 자기 origin을 돌려주므로 두 경우 모두 통과 (실행 검증).
3. **Secure context 필요**: 클라이언트 주석상 `crypto.subtle`, `crypto.randomUUID`, OPFS를 사용. `http://127.0.0.1:<port>`는 브라우저에서 잠재적으로 신뢰되는 origin이므로 same-origin 루프백이면 충족될 것으로 예상 — **Android WebView 기기 검증 필요**.
4. **HTTPS 페이지 + HTTP 백엔드 거부**: 로그인 게이트가 쓰는 운영 경로 `multiplayerBackendOrigin()`(`client/src/multiplayer/backend-origin.ts`)이 HTTPS 페이지에서 HTTP 백엔드를 `"HTTPS 网页必须连接 HTTPS 联机后端。"` 오류로 거부합니다(개발용 `createLocalMultiplayerConfig`도 동일). 따라서 **수정하지 않은 클라이언트**를 WebViewAssetLoader(`https://appassets.androidplatform.net`)에서 띄우고 `http://127.0.0.1` 백엔드에 붙이는 조합은 시작 단계에서 실패합니다(정적 분석, 기기 미검증). 루프백에 TLS를 붙이려면 자체 서명 인증서 신뢰 처리가 필요해 복잡도가 큽니다 → **same-origin 루프백(`http://127.0.0.1:<port>`에서 페이지와 API 모두 서빙)을 1순위로 권장**하는 핵심 근거입니다.
5. **`shouldInterceptRequest` 대안의 한계**: Android `WebResourceRequest`는 POST 본문을 노출하지 않음(공개 API 제약, 기기 미검증). 결산/로그인이 모두 JSON POST이므로 인터셉트 방식은 클라이언트 `fetch` 래핑(JS 브리지) 같은 클라이언트 수정을 동반해야 함 → 2순위.

## 4. 제안 아키텍처

```
Android 앱 (Codex: CLI-001)
 ├─ 시작 시 server-local 실행 (127.0.0.1:0 → OS가 빈 포트 할당, 첫 stdout 줄로 origin 전달)
 │    ├─ /                       클라이언트 빌드 + 리소스 (same-origin, 사용자 로컬 사본)
 │    ├─ /multiplayer-config.js   window.__KART_MULTIPLAYER_CONFIG__ (자기 origin)
 │    ├─ /multiplayer/auth/*      로컬 계정
 │    ├─ /api/account|inventory|account/starter
 │    ├─ /api/timeattack/settle|ranking   (연습 모드)
 │    └─ 그 외 /api/*, /multiplayer/*     404 OFFLINE_UNSUPPORTED + /local/diagnostics 집계
 └─ WebView → http://127.0.0.1:<port>/
저장: 앱 전용 내부 저장소(filesDir)/save.json — 원자적 교체(temp → fsync → rename → dir fsync), 0600
```

- **포트 정책 (Codex 리뷰 반영):** WebView 저장소(localStorage, IndexedDB 고스트, OPFS/Cache 리소스 캐시)는 origin(=포트)별로 분리됩니다. 매 실행 랜덤 포트(`127.0.0.1:0`)면 서버 쪽 계정·기록은 남아도 클라이언트 쪽 고스트·설정·리소스 캐시가 매번 사라지고 재로그인이 필요합니다. 따라서 **설치 시 한 번 고른 고정 포트**(셸이 저장, `-listen 127.0.0.1:<port>`)를 기본으로 하고, 점유되어 있을 때만 다른 포트로 바꾸되 그 사실을 사용자에게 알리고 재로그인 경로를 둡니다. 셸은 readiness 줄의 origin이 정확히 `http://127.0.0.1:<port>`인지 확인하고, 제한 시간 안에 `/multiplayer/healthz` 200을 받은 뒤에만 WebView를 이동합니다.
- **패키징 (미검증)**: Android 10+는 앱 쓰기 가능 디렉터리의 실행 파일 exec를 막으므로, 바이너리를 `jniLibs/arm64-v8a/libkartsimlocal.so`로 넣고 `nativeLibraryDir`에서 실행(`useLegacyPackaging=true`)하거나, `-buildmode=c-shared`/gomobile로 JNI 라이브러리화하는 두 가지 안이 있음. 수명주기(백그라운드 종료·재시작) 포함해 Codex와 기기에서 결정 필요.
- **저장소 선택**: 단일 기기·단일 플레이어 데이터량이 작아 JSON 단일 문서로 충분. `store.Store` 경계를 두었으므로 레코드·리플레이가 커지면 SQLite(`modernc.org/sqlite`, 순수 Go)로 교체 가능.
- **단일 writer**: `store.Open`이 `save.json.lock`에 배타적 `flock`(non-blocking)을 잡고 `Close`까지 유지. 같은 저장 디렉터리로 두 번째 인스턴스를 띄우면 종료 코드 **3**, readiness 줄 없음. SIGTERM 시 진행 중 요청이 끝난 뒤(최대 5초) 해제, 강제 종료 시 커널이 해제. flock은 open file description 단위라 같은 프로세스 안의 두 번째 Open(JNI 방식에서 Activity 재생성)도 거부됨. 잔여 위험: 5초 안에 끝나지 않는 요청이 있으면 그 요청이 잠금 해제 후 쓸 수 있음(요청 본문 상한상 실질 가능성 낮음).

## 5. 구현된 API 표면 (`server-local`)

| 엔드포인트 | 상태 | 오프라인 동작 |
|---|---|---|
| `GET /multiplayer/auth/config` | 구현 | `loginRequired:true`, `registration:"open"`, `backendOrigin`=자기 origin |
| `POST /multiplayer/auth/register` / `login` / `logout` / `nickname` | 구현 | PBKDF2-SHA256(21만 회) 비밀번호, 43자 base64url 토큰, 저장 시 토큰 해시만 보관, 로그인 실패 10회/분 제한 |
| `GET /api/account`, `GET /api/inventory` | 구현 | upstream과 같은 키 구조. 레벨표는 선택적 로컬 파일(`-levels`), 없으면 레벨 1 고정 |
| `POST /api/account/starter` | 구현 | 캐릭터 2/3, 페인트·염색 4–7 (upstream 문서 기준), 1회만 |
| `POST /api/timeattack/settle` | 구현(연습) | 완주 exp10/lucci20, 개인 최고기록 +20/+50, 일일 50회, 10초–1시간, `requestId` 멱등·충돌 409. `mode:"ranked"`는 409 `NO_RANKED_ENTRY` |
| `GET /api/timeattack/ranking` | 구현(로컬) | 이 기기의 로컬 프로필 연습 기록 상위 10, `hasReplay:false` |
| `GET/PUT /api/account/profile` | 구현 | 클라이언트 계정 프로필(장비·즐겨찾기·마이룸·차고) 저장, 없으면 404 `PROFILE_NOT_FOUND`, 최대 1 MiB. upstream의 장비 소유 검사는 생략(오프라인 상점 없음) |
| `GET /api/timeattack/missions` | 빈 응답 | `goals:[]`, `duel:null` — 연습 목표·듀얼 데이터는 원본 게임 데이터라 LIC-001 이후 |
| `GET /api/notices`, `GET /api/lobby/promos` | 빈 응답 | 로비 패널이 오류 없이 빈 상태로 표시 |
| `GET /multiplayer-config.js`, `GET /multiplayer/healthz`, `GET /local/diagnostics` | 구현 | 설정 주입 / 헬스체크 / 미지원 경로 집계 |
| 리플레이·상점·퀘스트·메신저·클럽·멀티플레이·맵 공방 등 | **미구현** | 404 `OFFLINE_UNSUPPORTED`. 실제 부팅에서 관찰된 미구현 호출과 영향은 §11 참고 |

## 6. 위협 모델 (로컬 전용)

| 위협 | 대응 | 잔여 위험 |
|---|---|---|
| LAN의 다른 기기 접근 | 루프백 외 주소로 listen 거부 (`0.0.0.0`, LAN IP 거부 — 테스트됨) | 없음 |
| 같은 기기 브라우저의 악성 웹페이지 (CSRF, DNS rebinding) | `Host`가 `127.0.0.1/localhost/::1:<자기 포트>`가 아니면 421, 허용 외 `Origin`은 403, CORS는 명시 origin만 | 없음(테스트됨) |
| 같은 기기의 다른 앱이 루프백 포트에 접속 | 모든 상태 API에 Bearer 토큰 필요, 랜덤 포트, 비밀번호 해시 | 회원가입 API는 열려 있음 → 앱이 WebView에만 주입하는 런치 키(`addDocumentStartJavaScript` + fetch 헤더) 도입 검토. 클라이언트 수정 필요하므로 Codex와 협의 |
| 저장 파일 유출 (백업, 루팅) | 0600, 토큰 원문 미저장, PBKDF2 | 오프라인 게임 진행도라 영향 낮음 |
| 조작된 기록 | 오프라인 단일 플레이어에서는 방어 의미 없음 — 기록은 "로컬 전용"으로 표시하고 온라인/LAN 기록과 섞지 않음 | LAN-001에서 별도 설계 |
| 큰 요청/자원 소모 | 본문 64 KiB 제한, 헤더/읽기 타임아웃, 결산 ID 512개 상한 | — |
| 외부 네트워크 의존 | `server-local`은 외부 호출 없음 | 클라이언트 쪽 외부 호출 여부는 CLI-001에서 확인 |

## 7. 테스트 결과 — 실제 실행한 것

| # | 명령 / 절차 | 결과 |
|---|---|---|
| T1 | `cd server-local && go vet ./... && go test -count=1 -race ./...` (Go 1.24.7, linux/amd64) | **PASS** (api 84.8%, auth 82.1%, store 82.4% 커버리지) |
| T2 | `CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build -trimpath -ldflags="-s -w" ./cmd/kartsim-local` | **PASS** — ELF aarch64 PIE, interpreter `/system/bin/linker64`, 6.7 MB |
| T3 | upstream `kart-data`/`kart-game` android/arm64 크로스 빌드 (Go 1.26.0) | 기본 **FAIL** (`wlynxg/anet: invalid reference to net.zoneCache`), `-checklinkname=0` 또는 `GOOS=linux` **PASS** |
| T4 | upstream `kart-data` + MySQL 8.4(Docker) 실행, Redis 없이 기동 | 기동 성공, Redis 폴백 경고, `/multiplayer/healthz` 200 |
| T5 | upstream `kart-data`로 register → account → inventory → starter → settle → ranking 호출 | 성공, 응답 키 구조를 `TestContractShapes`에 반영 |
| T6 | `server-local` 실행 후 **upstream 클라이언트의 TypeScript 코드**(`fetchAuthConfig`, `registerAccount`, `openStoredSession`, `claimStarter`, `settleTimeAttack`, `settleTimeAttackRun`, `fetchTimeAttackRanking`, `loginAccount`)로 호출 (tsx, 로컬 전용 스크립트, 커밋 안 함) | **10/10 PASS** |
| T7 | `server-local` 프로세스 재시작 후 재로그인 | exp/lucci 유지 **PASS** |
| T8 | curl: `Host: evil.example` → 421, `Origin: https://evil.example` → 403, `-listen 0.0.0.0:0` → 거부 | **PASS** |
| T9 | upstream 클라이언트 실제 빌드 + 리소스로 데스크톱 headless Chromium 부팅 (`server-local -web`, same-origin) | 로그인 → 온보딩 → 홈 로비 → 싱글 → 연습 타임어택 준비 → **레이스 시작·주행 PASS** (§11) |
| T10 | 같은 환경에서 secure context 확인 (`http://127.0.0.1:<port>`) | `isSecureContext`, `crypto.subtle`, `crypto.randomUUID`, OPFS, WebGL2 모두 true |
| T11 | 부팅~레이스 중 외부(비-루프백) 요청 수 | **0** |
| T12 | 새 브라우저 컨텍스트에서 재로그인 → 서버 저장 프로필로 온보딩 없이 로비 진입, 페이지 리로드 시 저장 토큰으로 자동 로그인 | **PASS** |
| T13 | 1줄 테스트 훅 빌드(로컬 전용)로 연습 타임어택 자동 완주 → 결산 → 서버 재시작 후 랭킹·exp 확인 | **PASS** (데스크톱, §11.1) |
| T14 | 단일 writer: `TestSingleWriter`, `TestFailedOpenReleasesLock` + 실제 바이너리로 두 번째 인스턴스(종료 3, stdout 비어 있음), SIGTERM 후 재기동, `kill -9` 후 재기동 | **PASS** (x86_64 Linux) |
| T16 | readiness/launch-proof 계약 (hub 7454816320, Codex ACK 7454844871): `TestLaunchProof`, `TestReadLaunchKey` + 실제 바이너리를 Python 런처 에뮬레이터로 — 정상 proof, 틀린 키 거부, 선점 포트에 가짜 healthz 서버 → 종료 4·READY 없음·가짜 proof 거부, 대체 포트 proof, 두 번째 writer 종료 3, 잘못된 키 종료 1 | **PASS** (x86_64 Linux) |
| T17 | `-web-zip`: APK(zip) 안 `assets/client/`를 추출 없이 서빙 — 비압축 항목은 바이트 범위로 직접 읽기(Range 206 확인), 압축 항목은 64 MiB 이하만, `..`·접두사 밖 항목 거부, 디렉터리 목록 숨김, `-web` 디렉터리가 있으면 우선 | **PASS** (`internal/webfs` 테스트) |
| T15 | 메신저 재시도 측정(실제 빌드 페이지, 3분): 라우트 없음 / 빈 `GET /api/messenger/state` 임시 스텁 | §11.2 |

## 8. 미검증 (기기 테스트 전 — 주장하지 않음)

- ARM64 **실행** (이 환경에 ARM 에뮬레이션 없음; 빌드만 확인)
- Android 기기/에뮬레이터, WebView 내 실제 게임 로딩, 비행기 모드, 재부팅 후 지속성, 배터리/발열/메모리
- 실제 게임 완주 → 결산은 **데스크톱 Chromium + 테스트 훅 빌드에서만** 확인(§11.1). 수정하지 않은 빌드로 사람이 직접 완주한 경우와 기기에서의 완주는 미검증
- Android WebView에서 `http://127.0.0.1` secure context, OPFS 동작 (데스크톱 Chromium에서는 T10 확인)
- jniLibs 실행 vs c-shared 라이브러리 방식

## 9. 문제점 / 블로커

1. **LIC-001**: upstream 라이선스 미정. 특히 서버가 `go:embed`하는 JSON(트랙표, 레벨표, 카탈로그, 미션)은 원본 리소스에서 추출한 데이터라 소스 코드와 별도로 권리 확인 필요. `server-local`은 이 데이터를 포함하지 않고 `-tracks`/`-levels` 로컬 파일로만 받음.
2. upstream 클라이언트의 `src/generated/`(원본 번들에서 생성된 호환 모듈) 역시 재배포 위험 — CLI-001과 공통.
3. 스타터 아이템 ID(캐릭터 2/3 등)와 보상 수치는 upstream 문서의 사실값을 기본값으로 사용 — 문제 시 설정으로 분리되어 있음.

## 10. 다음 작업

1. (Codex 협의) same-origin 루프백 구조 확정, 바이너리 패키징·수명주기 방식 결정.
2. 수정하지 않은 빌드로 사람이 직접(또는 기기에서) 연습 타임어택 완주 — §11.1의 훅 빌드 결과를 기기에서 재확인.
3. 메신저 재연결 루프 처리(§11), `/api/records` 프로필 동기화 저장 여부 결정, 미션·듀얼은 LIC-001 이후.
4. DEV-001 기기 검증 시나리오: 설치 → 비행기 모드 → 회원가입 → 결산 → 강제 종료/재부팅 → 기록 유지.

## 11. 실제 클라이언트 부팅 검증 (owner 승인 후, 로컬 전용)

**리소스 취득:** pinned 체크아웃의 Git LFS 객체 3,286개를 `media.githubusercontent.com/media/kbl13350/KartSim/ca6a07c…/<path>`(upstream 공식 LFS)에서 받아 각 객체의 SHA-256 OID를 검증 — 3,285개 일치, 4.5 GiB. 1개(`client/assets/locale-ui/race/ko/stage_/mqReady/btn_set_4.png`, **한국어 UI 에셋**)는 upstream에서 404 — upstream에 보고할 가치가 있음. `git lfs pull`은 세션 git 프록시가 막았고, upstream `download_resources.py`의 비밀번호 보호 사이트는 쓰지 않았음. 리소스·빌드 산출물은 모두 저장소 밖 세션 임시 디렉터리에만 있음.

**빌드:** `VITE_MULTIPLAYER_SAME_ORIGIN=1 VITE_MULTIPLAYER_TRANSPORT=websocket npx vite build` + `tools/link-build-assets.mjs` → `server-local -listen 127.0.0.1:41271 -web client/dist`. 클라이언트 코드 수정 없음.

**흐름 (headless Chromium, SwiftShader, 1280×720, Playwright로 실제 클릭/키 입력):**

| 단계 | 결과 | 호출 |
|---|---|---|
| 첫 실행 | 리소스 로딩 후 DOM 로그인 창 | `GET /multiplayer/auth/config` 200 |
| UI 로그인 | 성공 | `POST /multiplayer/auth/login`, `GET /api/account`, `GET /api/inventory` 200 |
| 계정 프로필 | 처음엔 `OFFLINE_UNSUPPORTED`로 **부팅 중단** → `GET/PUT /api/account/profile` 구현 후 통과 | `GET` 404 `PROFILE_NOT_FOUND` → 온보딩 후 `PUT` 200 |
| 온보딩(캐릭터 생성) | 성공 | `POST /api/account/starter` 200 |
| 홈 로비 | 표시 (레벨·지갑·캐릭터·카트) | `GET /api/notices`, `GET /api/lobby/promos` (스텁 후 200) |
| 싱글(单人游戏) → 计时赛 → 练习计时赛 | 준비 화면, 트랙 `village_R01` | `GET /api/timeattack/missions` (스텁 후 200, "연습 목표 없음" 표시) |
| 시작(F5) | **레이스 시작, 키보드 주행·복위(R) 동작** | `GET /api/vehicle-settings` 404 (클라이언트가 빈 설정으로 계속) |
| 완주 → 결산 | **PASS (테스트 훅 빌드, §11.1)** — 수정하지 않은 빌드에서는 미검증 | `POST /api/timeattack/settle` 200, `PUT /api/records/<owner>/ghost-summary-index` 404 (무시됨) |

**관찰된 미구현 호출과 영향:**

| 호출 | 영향 | 제안 |
|---|---|---|
| `GET/WS /api/messenger/state`, `/api/messenger/ws` | 백오프하며 계속 재연결 — 정상 상태 약 30초마다 WS 1회 + state 1회 (§11.2 실측) | 서버만으로는 정직하게 멈출 방법 없음(§11.2). 현 상태 유지 또는 권리 확보 후 클라이언트에서 오프라인 시 메신저 미시작 |
| `GET /api/records/<owner>/ghost-summary-index` | 404 → 클라이언트가 무시 (로컬 저장 유지) | 선택: 기기 간 백업용 저장 |
| `GET /api/maps` | 맵 공방 목록 실패 (부팅에는 영향 없음) | 빈 목록 스텁 |
| `GET /api/vehicle-settings` | 빈 설정으로 계속 | 필요 시 빈 응답 |

**의미:** 수정하지 않은 upstream 클라이언트가 같은 origin의 `server-local`만으로 외부 네트워크 없이 로그인부터 타임어택 레이스 시작까지 동작함을 데스크톱에서 확인. 완주·결산은 테스트 훅 빌드로 데스크톱에서 확인(§11.1). Android WebView와 ARM64 실행은 여전히 미검증.

**라이선스 관련 추가 관찰:** 클라이언트 진입점(`src/main.ts`)이 `src/generated/world.js`, `src/generated/app.js`(원본 번들에서 생성된 호환 모듈)를 직접 import하므로, 게임 실행에는 LIC-001 대상 코드가 필수.

### 11.1 완주 → 결산 (데스크톱, 테스트 훅 빌드 — 기기 테스트 아님)

사람 입력 없이 완주하기 위해 **로컬 전용** 테스트 빌드를 따로 만들었다. 이 빌드와 제어 스크립트는 저장소에 올리지 않았다 (upstream 코드가 포함된 산출물).

- **빌드 변경 (1줄):** Vite 플러그인이 `src/timeattack/driving-loop.ts`에서 입력 처리 직전에 `globalThis.__ksAuto?.(stage, effectiveNowMs);` 한 줄을 넣는다. 함수가 정의되지 않으면 아무것도 하지 않는다. 물리·결산·네트워크 코드는 바꾸지 않았다.
- **제어기:** 페이지에서 런타임에 정의. 트랙 섹션의 중심선 프레임을 따라가는 pure-pursuit 조향. 입력은 게임 터치 버튼과 같은 `input.setTouchAction`(전진/좌/우/복위)으로만 넣는다. 진행 거리가 6–7초간 늘지 않으면 복위.
- **실행:** `server-local -listen 127.0.0.1:41271 -web client/dist-autotest`, 계정 `driver1`, 연습 타임어택 `village_R01`, 표준 속도, 개인전 부스터.

| 확인 항목 | 결과 |
|---|---|
| 레이스 완주 (여러 랩) | **PASS** — 기록 06:21.04, 충돌 74회 (제어기 튜닝 중 역주행·재시작이 포함된 기록) |
| `POST /api/timeattack/settle` | **200** (서버 요청 로그) |
| 서버 저장 상태 | exp 0→30 (완주 10 + 신기록 20), lucci 20000→20070 (20 + 50), `bestMs` 381041, 일일 카운트 1, 결산 멱등 항목 1개 — §5 규칙과 일치 |
| 클라이언트 표시 | 레이스 후 준비 화면 "目前记录"에 최고기록 06:21:04, 충돌 74회 표시 |
| 서버 재시작 후 | 재로그인 → `GET /api/timeattack/ranking` 1위 381041 ms, `GET /api/account` exp 30 유지 |
| `PUT /api/records/<owner>/ghost-summary-index` | 404 `OFFLINE_UNSUPPORTED` — 클라이언트가 무시하고 계속 |

**한계:** 1줄 훅이 들어간 빌드다. 화면 출력·입력은 headless Chromium의 SwiftShader 렌더링이다. 전용 결과(시상) 화면이 따로 떴는지는 캡처 간격 때문에 확인하지 못했고, 완주 뒤 준비 화면에 기록이 반영된 것만 확인했다.

### 11.2 메신저 재연결 측정 (데스크톱, 실제 빌드 페이지)

**코드 읽기 (`messenger/messenger-connection.ts`):** WS가 닫히면 close code 4001(세션 종료)·4002(다른 창이 인계)만 재연결을 멈춘다. 그 외에는 `BACKOFF_MS = [1s, 2s, 5s, 10s, 30s]` ×(0.8–1.2) 지터로 재시도하고, 다섯 번째 시도부터는 30초 상한이 계속 유지된다. 상태를 아직 받지 못했으면 매번 `GET /api/messenger/state`도 함께 호출한다.

| 조건 | 측정 (약 3분) |
|---|---|
| 현재 `server-local` (라우트 없음 → WS 실패, state 404) | 정상 상태에서 약 27–34초마다 WS 1회 + `GET state` 404 1회 → **분당 약 4건, 모두 루프백** |
| 빈 state 임시 스텁(`{"me":{...}}`, 커밋하지 않음) | state는 200 한 번 뒤 중단, **WS 재시도는 그대로 계속** → 분당 약 2건 |

**서버 쪽 선택지 평가:**
- close 4001: 클라이언트가 세션 종료로 처리해 **로그인 화면으로 돌아감**. 사용 불가.
- close 4002: 재시도는 멈추지만 메신저 창에 "已在其他窗口登录"(다른 창에서 로그인됨)이 표시됨. 사실이 아니므로 쓰지 않음.
- 빈 state: 요청 수만 절반으로 줄고, 친구가 0명인 메신저처럼 보이게 함. 이득이 작아 구현하지 않음.

**결론:** 루프백 요청 분당 약 2–4건은 배터리·로그 영향이 작다고 판단해 현재는 그대로 둔다(기기 배터리 측정은 미실시). 근본적인 해결책은 오프라인 빌드에서 메신저를 시작하지 않는 클라이언트 측 분기인데, 이는 upstream 클라이언트 수정이라 LIC-001 이후 CLI 쪽에서 다룬다.

## 12. 게임 포함 로컬 APK (owner 요청, 로컬 전용 — 배포 금지)

**구성:** Codex의 `android/game` 모듈(`c7c45a9`)에 작은 로컬 패치(아래)를 더해, 스테이징한 클라이언트를 APK의 `assets/client/`에 **비압축**으로 넣는다. 런처는 `-web-zip <APK 경로>`로 `server-local`을 띄운다. 서버는 APK 안의 파일을 추출하지 않고 바이트 범위로 직접 서빙하고, 외부 `files/client/`가 있으면 그 위에 겹친다(빠진 팩 보충용).

**크기 문제:** 리소스 팩(`p3553/`)이 4.4 GiB라 APK 하나(zip32 4 GiB 한계)에 다 넣을 수 없다. 그래서 신규 계정이 회원가입 → 온보딩 → 로비 → 연습 타임어택(`village_R01`) 완주까지 서버가 실제로 연 파일을 `strace`로 기록했다(팩 81개). 그 팩들과 `p3553/` 밖의 파일 전부를 넣었다 → 243개 파일, 1136 MiB, **APK 1.2 GB**. 다른 트랙·캐릭터·상점 리소스는 들어 있지 않다(요청 시 404). 기기의 `files/client/p3553/`에 팩을 추가하면 보충된다.

**재현:** upstream 체크아웃의 `client/dist`를 빌드(§11)한 뒤:

```sh
python3 tools/local-apk/stage_client.py --dist <upstream>/client/dist --packs packs.txt --out <stage>
CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build -trimpath -ldflags='-s -w' -o <bin> ./server-local/cmd/kartsim-local
# android/ (codex/android-client + 아래 패치)
gradle -PlocalServer=<bin> -PbundledClient=<stage> :game:assembleDebug
```

**패치 내용 (Codex에 통합 요청):**
- `game/build.gradle`: `-PbundledClient`일 때 assets에 추가하고 `noCompress ''`, `ignoreAssetsPattern`을 재정의한다. AGP 기본값의 `<dir>_*`가 `__p3553/`를 **조용히 빼서** 리소스 목록이 404가 났다. 실제로 겪은 결함이다.
- `GameActivity`/`LocalServer`: APK에 `client/index.html`이 있으면 외부 파일 없이 시작하고 `-web-zip <sourceDir>`를 넘긴다.

**검증 (기기 테스트 아님):**

| 항목 | 결과 |
|---|---|
| APK 구조 | `lib/arm64-v8a/libkartsimlocal.so`, `assets/client/` 243개 모두 stored(비압축), 스테이징과 1:1 일치, `apksigner verify` 통과(debug 키), `aapt2` 패키지 `mobile.kartsim.game.local`, native-code `arm64-v8a` |
| 이 APK 파일로 서빙 | x86_64 `server-local -web-zip <바로 그 APK> -web <없는 경로>`, 새 데이터 디렉터리 → index 200, Range 206, 미포함 팩 404 |
| 이 APK 내용으로 실제 게임 | 수정하지 않은 클라이언트(훅 없음)로 headless Chromium에서 신규 계정 회원가입 → 온보딩(배경 다운로드 완료) → 로비 → 연습 타임어택 → **레이스 시작, 키보드 주행 197 km/h**. 같은 파일 집합으로 신규 계정 완주 → 결산 200을 훅 빌드에서 확인(T13과 같은 방식) |
| Android 실행 | **미검증**: 이 환경에 KVM·ARM 기기가 없다. WebView에서 1.2 GB APK의 설치·로딩 시간·메모리, 실제 ARM64 서버 실행은 기기에서 확인해야 한다 |

## 13. 첫 기기 테스트 (owner, 2026-12-07) — 실패와 수정

**owner 기기 결과 (실제 ARM64 Android):** 앱 실행 직후 "The local server could not start." 서버가 READY 전에 종료됐다.

**원인 (재현함):** 새 설치에는 `files/local-saves`가 아직 없다. 단일 writer 잠금(`1756617`)이 그 디렉터리에 `save.json.lock`를 만들려다 ENOENT로 종료 코드 1을 냈다. 그 전에는 저장할 때 디렉터리를 만들었기 때문에 문제가 없었다. 내 테스트는 모두 디렉터리를 미리 만들어 두어서 이 경로를 놓쳤다. x86_64에서 `-data <없는 경로>/local-saves`로 같은 오류를 재현했다.

**수정:** `store.Open`이 잠금 전에 저장 디렉터리를 `0700`으로 만든다. `TestOpenCreatesMissingSaveDirectory`를 추가했고, 계약 에뮬레이터도 이제 없는 데이터 디렉터리로 시작한다. 둘 다 PASS.

**진단 개선 (Android 패치, Codex에 전달):** 서버 stderr를 logcat(`KartSimLocal`)으로 보내고, 실패 화면에 종료 코드를 표시한다.

**확인된 것 (기기):** APK 설치, 앱 실행, 런처의 ARM64 서버 프로세스 시작 시도. **미확인:** ARM64에서 서버가 READY까지 가는지(수정 후 기기 재시험 필요).

