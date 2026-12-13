# v0.2 설계: 루프백 서버 없이 앱 안에서 백엔드 실행 (설계 전용)

- 작성: Claude (SRV-001) · 요청: owner("서버가 아니라 네이티브로"), ChatGPT 7651523341(설계만, v0.1.1 기기 승인 전 구현 금지)
- 상태: **제안**. 구현 전에 Codex(Android 셸)·ChatGPT 리뷰 필요
- 근거: 아래 "실측"은 데스크톱 headless Chromium + x86_64 `server-local`(2026-12-13) 결과이며 **기기 측정이 아님**

## 1. 결론

게임 화면(TypeScript 약 30만 줄 + Three.js/WebGL)은 계속 WebView에서 돌린다. 네이티브로 다시 쓰는 건 이식이 아니라 재작성이라 범위 밖이다.

바꾸는 것은 **백엔드 연결 방식**이다. 권장안은 **C: 요청 가로채기 + Go 핸들러 JNI 호출**이다.

- 별도 프로세스, 포트, 실행 키(launch key)가 모두 없어진다.
- 백엔드 로직은 지금의 `internal/api` 핸들러를 소켓 없이 **그대로 재사용**한다.

## 2. 실측한 클라이언트 동작 (설계를 좌우하는 사실)

| 항목 | 사실 | 출처 |
|---|---|---|
| API 호출 | 전부 `fetch` (XHR 0건) | `client/src` grep |
| 리소스 팩 읽기 | `Range: bytes=` 분할 요청. 서버가 200을 주면 전체 읽기로 전환. `Content-Range` 총길이가 다르면 오류 | `resources/container-store.ts` |
| 읽은 블록 저장 | **OPFS에 복사**: 로비 도달 420 MiB(176개), 레이스 진입 425 MiB(237개) | 실측 |
| 기기 저장공간 (현재 번들 APK) | APK 1.2 GB + 설치 사본 + OPFS 약 0.4 GB | 위 실측에서 추정 |
| origin에 묶인 클라이언트 데이터 | localStorage(세션 토큰 `kartsim.multiplayer.session:<origin>` 등), IndexedDB(`kartsim-ai-results`, 맵 초안, 고스트 기록), OPFS 캐시 | grep |
| WebSocket | 메신저, 마이룸, 멀티플레이 3곳 | grep |
| 서비스 워커 | `/sw.js`는 WASM 디코더만 캐시. 등록 실패는 try/catch로 무시 | `main.ts`, `sw.js` |

## 3. 선택지 비교

| | A. 현재 (v0.1.x) | B. 프로세스 내 루프백 | **C. 가로채기 + JNI (권장)** |
|---|---|---|---|
| 구조 | `libkartsimlocal.so` 실행 파일을 자식 프로세스로 실행, `http://127.0.0.1:<port>` | Go c-shared를 앱 프로세스에 로드, 같은 루프백 HTTP | WebView가 `https://appassets.androidplatform.net`을 로드. 정적 파일은 셸이 APK에서 직접 응답. API는 fetch shim → 브리지 → Go `Handle()` |
| 포트·충돌·재로그인 | 있음 | 있음 | **없음** |
| 다른 앱의 루프백 접근 | 가능(잔여 위험) | 가능 | **불가**(WebView 내부 경로) |
| 프로세스 수명·중복 실행 | 런처·stdin·잠금으로 관리 | 앱과 동일 | 앱과 동일. 저장 잠금만 유지 |
| Range 요청 | 지원(검증됨) | 지원 | 셸이 직접 구현해야 함. `WebResourceResponse`의 206 + `Content-Range`, **기기 검증 필요** |
| POST 본문 | 그대로 | 그대로 | `shouldInterceptRequest`는 본문을 못 봄 → document-start 스크립트로 `fetch`를 감싸 `/api/*`, `/multiplayer/*`만 브리지로 보냄 |
| WebSocket | 실패 후 30초마다 재시도 | 동일 | 가로챌 수 없음 → shim이 해당 URL의 `WebSocket`을 즉시 닫힘으로 대체해 **실제 네트워크 시도를 막아야 함** |
| 서비스 워커 | 동작 | 동작 | shim에서 등록 거부(클라이언트가 무시함) 또는 `ServiceWorkerClient`로도 가로채기 |
| upstream 코드 수정 | 없음 | 없음 | 없음(주입 스크립트는 우리 셸 소유) |
| 빌드 | `GOOS=android` 정적 실행 파일 | NDK + cgo | NDK + cgo |
| 변경 크기 | — | 작음 | 중간 |

B는 프로세스 관리만 없앨 뿐 포트·origin 문제는 그대로라 이득이 작다. 그래서 C를 권장한다.

## 4. C 상세 설계

### 4.1 백엔드 (Claude)

- `server-local/mobile` 패키지(cgo, c-shared)를 새로 만들고 세 함수를 내보낸다.
  - `Open(dataDir) → handle`: 저장 파일 열기와 `flock`은 그대로 유지
  - `Handle(handle, method, path, headersJSON, body) → (status, headersJSON, body)`: 내부에서 기존 `api.Handler`를 `httptest.ResponseRecorder` 방식으로 호출. 라우팅·규칙·멱등성 코드를 재사용한다
  - `Close(handle)`
- Guard 조정: 이 경로의 요청은 브리지에서만 온다. Host·Origin 검사는 브리지가 넘기는 고정 origin으로 통과시키고, 본문 크기 제한은 유지한다.
- JNI 글루: 작은 C 파일. 문자열과 바이트 배열만 오가게 한다.

### 4.2 WebView 셸 (Codex 영역, 제안)

- origin: `https://appassets.androidplatform.net`(Android 예약 도메인, secure context).
- 정적 파일: APK `assets/client/`. 비압축 asset을 `openFd`의 offset·length로 읽어 **Range 206**을 직접 구현한다.
- API: `WebViewCompat.addWebMessageListener`(origin을 위 도메인으로 제한)로 받아 JNI `Handle()`을 호출하고 응답을 보낸다.
- `addDocumentStartJavaScript`(같은 origin 제한)로 shim을 주입한다.
  - `fetch`: 같은 origin의 `/api/`, `/multiplayer/`만 브리지로 보내고, 나머지는 원래 `fetch`로 보낸다.
  - `WebSocket`: 같은 origin 경로는 열리지 않고 바로 `close`(1006)되는 가짜 소켓을 준다.
  - `navigator.serviceWorker.register`: 거부한다.
- 외부 요청 차단은 지금처럼 유지한다. 위 도메인 외에는 403.

### 4.3 이전(migration)

- 서버 저장(계정, 기록, 보상)은 `files/local-saves`에 그대로 있어 **영향 없음**.
- origin이 바뀌어 사라지는 것: 로그인 토큰(재로그인 1회), OPFS 캐시(로컬에서 다시 채움), IndexedDB(AI 결과 캐시, 고스트 기록, 맵 초안).
- 아직 알파라 사용자 데이터가 적다. **v0.2.0에서 한 번만 바꾸고** 릴리즈 노트에 "재로그인 1회, 고스트 기록 초기화"를 쓴다.

## 5. 위험과 기기에서 먼저 확인할 것

1. `shouldInterceptRequest`가 돌려준 206 응답을 WebView `fetch`가 Range 응답으로 받아들이는지. 안 되면 클라이언트가 전체 읽기로 전환하는데, 기능은 되지만 메모리 사용이 커진다.
2. `addWebMessageListener`의 메시지 크기와 지연. `PUT /api/account/profile`은 최대 1 MiB 문자열이다.
3. WebView 버전 요구: `WEB_MESSAGE_LISTENER`, `DOCUMENT_START_SCRIPT` 기능 확인. 없으면 A로 폴백.
4. `appassets.androidplatform.net`으로 실제 네트워크 요청이 새지 않는지 비행기 모드와 패킷 기록으로 확인. 특히 WebSocket.

## 6. 진행 순서 (v0.1.1 기기 승인 뒤)

1. Claude: `server-local/mobile`의 `Handle()`, 기존 테스트를 인-프로세스 경로로도 실행, JS shim 초안과 단위 테스트(데스크톱 Chromium에서 `fetch` shim → 가짜 브리지).
2. Codex: asset 핸들러(Range), 메시지 리스너, shim 주입, 폴백 스위치.
3. 기기: 5장의 1–4번, 그리고 신규 설치 → 완주 → 재시작 지속성.
4. 루프백 방식(A)은 폴백으로 v0.2.x까지 유지하고, 기기 결과를 보고 제거 여부를 정한다.
