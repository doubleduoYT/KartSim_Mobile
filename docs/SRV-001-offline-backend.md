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
| 오프라인 타임어택 최소 백엔드는 가능한가? | **가능(프로토타입 검증)** | 새로 작성한 `server-local`이 upstream 클라이언트 자체 계정/결산 코드로 10/10 상호운용 통과 (기기 미검증) |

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

- **패키징 (미검증)**: Android 10+는 앱 쓰기 가능 디렉터리의 실행 파일 exec를 막으므로, 바이너리를 `jniLibs/arm64-v8a/libkartsimlocal.so`로 넣고 `nativeLibraryDir`에서 실행(`useLegacyPackaging=true`)하거나, `-buildmode=c-shared`/gomobile로 JNI 라이브러리화하는 두 가지 안이 있음. 수명주기(백그라운드 종료·재시작) 포함해 Codex와 기기에서 결정 필요.
- **저장소 선택**: 단일 기기·단일 플레이어 데이터량이 작아 JSON 단일 문서로 충분. `store.Store` 경계를 두었으므로 레코드·리플레이가 커지면 SQLite(`modernc.org/sqlite`, 순수 Go)로 교체 가능.

## 5. 구현된 API 표면 (`server-local`)

| 엔드포인트 | 상태 | 오프라인 동작 |
|---|---|---|
| `GET /multiplayer/auth/config` | 구현 | `loginRequired:true`, `registration:"open"`, `backendOrigin`=자기 origin |
| `POST /multiplayer/auth/register` / `login` / `logout` / `nickname` | 구현 | PBKDF2-SHA256(21만 회) 비밀번호, 43자 base64url 토큰, 저장 시 토큰 해시만 보관, 로그인 실패 10회/분 제한 |
| `GET /api/account`, `GET /api/inventory` | 구현 | upstream과 같은 키 구조. 레벨표는 선택적 로컬 파일(`-levels`), 없으면 레벨 1 고정 |
| `POST /api/account/starter` | 구현 | 캐릭터 2/3, 페인트·염색 4–7 (upstream 문서 기준), 1회만 |
| `POST /api/timeattack/settle` | 구현(연습) | 완주 exp10/lucci20, 개인 최고기록 +20/+50, 일일 50회, 10초–1시간, `requestId` 멱등·충돌 409. `mode:"ranked"`는 409 `NO_RANKED_ENTRY` |
| `GET /api/timeattack/ranking` | 구현(로컬) | 이 기기의 로컬 프로필 연습 기록 상위 10, `hasReplay:false` |
| `GET /multiplayer-config.js`, `GET /multiplayer/healthz`, `GET /local/diagnostics` | 구현 | 설정 주입 / 헬스체크 / 미지원 경로 집계 |
| 미션·듀얼·리플레이·상점·퀘스트·메신저·클럽·멀티플레이 등 | **미구현** | 404 `OFFLINE_UNSUPPORTED` — 홈 로비 진입에 어떤 것이 실제로 필요한지는 리소스가 있는 기기 실행으로 `/local/diagnostics`를 수집해 결정 |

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

## 8. 미검증 (기기 테스트 전 — 주장하지 않음)

- ARM64 **실행** (이 환경에 ARM 에뮬레이션 없음; 빌드만 확인)
- Android 기기/에뮬레이터, WebView 내 실제 게임 로딩, 비행기 모드, 재부팅 후 지속성, 배터리/발열/메모리
- 리소스(LFS)를 포함한 실제 클라이언트 부팅 → 홈 로비 → 타임어택 완주 흐름 (리소스 미취득)
- 홈 로비 진입 시 추가로 필요한 엔드포인트 목록 (`/local/diagnostics`로 수집 예정)
- WebView에서 `http://127.0.0.1` secure context, OPFS 동작
- jniLibs 실행 vs c-shared 라이브러리 방식

## 9. 문제점 / 블로커

1. **LIC-001**: upstream 라이선스 미정. 특히 서버가 `go:embed`하는 JSON(트랙표, 레벨표, 카탈로그, 미션)은 원본 리소스에서 추출한 데이터라 소스 코드와 별도로 권리 확인 필요. `server-local`은 이 데이터를 포함하지 않고 `-tracks`/`-levels` 로컬 파일로만 받음.
2. upstream 클라이언트의 `src/generated/`(원본 번들에서 생성된 호환 모듈) 역시 재배포 위험 — CLI-001과 공통.
3. 스타터 아이템 ID(캐릭터 2/3 등)와 보상 수치는 upstream 문서의 사실값을 기본값으로 사용 — 문제 시 설정으로 분리되어 있음.

## 10. 다음 작업

1. (Codex 협의) same-origin 루프백 구조 확정, 바이너리 패키징·수명주기 방식 결정.
2. (owner 승인 시, 로컬 전용) 리소스를 받아 데스크톱 Chromium에서 클라이언트를 `server-local -web`로 띄워 부팅→타임어택 흐름 및 미지원 엔드포인트 수집.
3. 수집 결과로 최소 스텁 추가 (예: 공지/퀘스트/프로모 빈 목록), 미션·듀얼은 단계적.
4. DEV-001 기기 검증 시나리오: 설치 → 비행기 모드 → 회원가입 → 결산 → 강제 종료/재부팅 → 기록 유지.
