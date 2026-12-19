# Q의 외부 MCP 서버 인증 구현 계획

**상태** 개발본 구현 · 외부 서비스 검증 전 · **검토 기준** 2026-12-19, Q [v2.5.0](https://github.com/snowmerak/q/tree/v2.5.0), MCP 2026-07-28

Q가 외부 MCP 서버에 접속할 때 서버별로 인증하고, 사용자가 **설정 → Tools, Browser Control & MCP**에서 연결 상태를 확인하고 복구할 수 있게 한다. 이 문서의 설정 키와 API는 구현 제안이다. 현재 릴리즈에서 쓸 수 있는 설정은 [현재 동작](#현재-동작)에 한정한다.

**권장 순서**는 환경변수 기반 정적 인증을 먼저 배포하고, 사용자 동의가 필요한 OAuth 로그인, 재시작 후 인증 복원 순으로 확장하는 것이다. 각 단계는 별도로 검증하고 배포할 수 있다. Q가 MCP 서버로 동작하는 기능, Gateway의 `no_auth`와 API 키, LLM provider 로그인, 도구 실행 승인 정책은 변경하지 않는다.

## 구현 현황

v2.5.0 이후 개발본에는 환경변수·OS 저장소 기반 정적 인증, 발급자 자동 탐색, 공개 클라이언트의 동적 등록(DCR)과 수동 등록, OAuth 로그인과 갱신, 서버별 상태와 재연결, stdio 환경변수 마스킹이 포함된다. 실제 계약은 [설정과 저장](./config-and-storage.md#mcp-서버-인증) 및 [관리 API](./api-and-events.md#mcp-관리)에 정리했다. 아래 표와 단계별 계획은 v2.5.0을 기준으로 작성했다. CIMD는 후속 범위다.

Windows ARM64에서 로컬 TLS MCP 서버, 모의 OAuth 발급자, 실제 루프백 콜백과 임시 Windows 자격 증명으로 검증했다. 로그인과 취소, 갱신 중복 방지, 저장과 복원, 권한 부족 응답 후 도구 재실행 방지, 관리 API 격리를 확인했다. 엘린의 공개 메타데이터로 발급자와 로그인·등록 주소를 확인했다. POST 전용 MCP와 별도 로그인 호스트를 재현한 테스트에서 동적 등록과 재시작 후 갱신을 확인했다. 엘린 실서버의 등록과 계정 로그인, macOS Keychain, Linux Secret Service는 아직 검증하지 않았다.

## 현재 동작

| 위치 | v2.5.0에서 확인한 내용 | 구현에 미치는 영향 |
|---|---|---|
| [MCPServerConfig 및 검증](../../pkg/app/config/config.go) · [웹 타입](../../web/src/client/types.ts) · [설정 화면](../../web/src/features/settings/components/ToolsAndMcpTab.tsx) | HTTP는 URL만 받는다. stdio는 JSON의 `env`를 지원하지만 화면에서는 명령과 인자만 편집한다. | 기존 설정은 인증 없이 계속 읽어야 한다. |
| [connectMCPServer](../../pkg/task/mcp_browser.go) | stdio는 부모 환경을 상속하고 지정한 값을 `os.ExpandEnv`로 확장한다. HTTP는 일반 `http.Client`를 `mcp.StreamableClientTransport`에 넘긴다. 연결과 도구 목록 조회는 합쳐서 15초, 도구 호출은 60초로 제한된다. | 사용자 로그인을 기존 연결 시간에 포함하면 동의 중에 연결이 끊긴다. |
| [MCPManager.Configure](../../pkg/task/mcp_browser.go) · [도구 레지스트리](../../pkg/task/registry.go) | 활성 서버를 순차 연결한 뒤 세션과 도구를 교체하고 이전 세션을 닫는다. 도구 핸들러가 세션을 캡처한다. | 한 서버의 재인증이 다른 서버나 이미 실행 중인 호출을 끊지 않도록 수명을 분리한다. |
| [App.reloadProviders](../../pkg/app/app.go) · [관리 API](../../pkg/app/http.go) | 연결 실패 문구를 `mcpDegraded`에 합친다. 설정 변경 또는 실패 상태에서 재구성이 일어난다. `Config.Redact`는 MCP의 기존 `env` 값을 지우지 않는다. | 자동 로그인 반복을 차단한다. HTTP 오류와 기존 stdio 비밀값이 설정 응답이나 모델에 노출되지 않도록 먼저 정리한다. |

## 지원 범위와 설정 계약

[MCP Authorization](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization)은 HTTP 전송에 OAuth 기반 권한 부여를 정의하고 stdio에는 환경변수 사용을 권장한다. Q는 레거시 서버를 위해 고정 토큰, 사용자 지정 헤더와 [HTTP Basic](https://www.rfc-editor.org/rfc/rfc7617.html)도 제공한다. 이 세 방식은 사용자가 직접 선택하는 호환 기능이다.

아래는 제안하는 `config.json`의 부분 예시다. 환경변수 이름만 저장한다. `auth`를 생략하면 기존 동작을 유지한다.

```json
{
  "tools": {
    "mcp_servers": [
      {
        "id": "search",
        "enabled": true,
        "transport": "http",
        "url": "https://search.example.com/mcp",
        "auth": { "type": "bearer", "token_env": "Q_SEARCH_TOKEN" }
      },
      {
        "id": "reports",
        "enabled": true,
        "transport": "http",
        "url": "https://reports.example.com/mcp",
        "auth": { "type": "headers", "headers_env": { "X-API-Key": "Q_REPORTS_KEY" } }
      },
      {
        "id": "calendar",
        "enabled": true,
        "transport": "http",
        "url": "https://calendar.example.com/mcp",
        "auth": {
          "type": "oauth",
          "issuer": "https://auth.example.com",
          "client_id": "q-desktop-example"
        }
      }
    ]
  }
}
```

| 전송 및 선택값 | 필드와 동작 |
|---|---|
| HTTP, 생략 또는 `none` | 추가 인증 헤더 없이 연결한다. 401을 받으면 설정에서 인증 방법을 선택하도록 안내한다. |
| HTTP, `bearer` | `token_env`에서 원문 토큰을 읽고 `Authorization: Bearer …`를 한 번 붙인다. |
| HTTP, `headers` | `headers_env`는 헤더 이름을 환경변수 이름에 매핑한다. API 키와 추가 헤더를 여러 개 지정할 수 있다. |
| HTTP, `basic` | `username_env`, `password_env`를 읽어 `Request.SetBasicAuth`를 사용한다. 사용자 이름의 콜론은 거절한다. |
| HTTP, `oauth` | `issuer`를 생략하면 자동 탐색하고 `client_id`를 생략하면 로그인 시 공개 클라이언트를 동적으로 등록한다. 배포 바이너리에 클라이언트 비밀키를 넣지 않는다. |
| stdio | 기존 `env`를 유지하고 환경변수 참조 편집기를 제공한다. HTTP용 `auth`와 혼용하지 않는다. 부모 환경 상속을 별도로 고지한다. |

- **저장 시** Go와 TypeScript에서 같은 선택값과 필드 조합을 검증한다. 사용하지 않는 인증 필드, 인라인 비밀값 필드, 빈 이름, 헤더 이름의 대소문자 중복, 개행 및 제어문자를 거절한다. 사용자 지정 헤더가 `Authorization`, `Proxy-Authorization`, `Cookie`, `Host`, 전송·콘텐츠 헤더, `Origin`, `Mcp-*`, `Last-Event-ID`를 덮어쓰지 못하게 한다. HTTP 인증을 켠 서버는 HTTPS만 허용하고 URL의 사용자 정보와 쿼리 토큰은 거절한다.
- **연결 시** 백엔드가 `os.LookupEnv`로 값을 읽고 실제 헤더 값도 검증한다. 참조가 없거나 비었으면 해당 서버만 `missing_secret`으로 두고 요청을 보내지 않는다. 프로세스 밖에서 환경변수를 바꿨다면 Q 재시작이 필요할 수 있다. 인증 실패 시 무인증으로 전환하지 않는다.
- **전송 시** 서버마다 전용 `http.Client`를 생성한다. 정적 인증은 `RoundTripper`에서 요청과 헤더를 복제하고 저장된 MCP endpoint와 대상이 일치할 때만 주입한다. POST, SSE 연결 및 재연결 GET, 세션 종료 DELETE에 동일한 규칙을 적용한다. 인증된 MCP 호출은 리다이렉트를 따라가지 않는다. OAuth 탐색·교환용 HTTP 클라이언트와 헤더를 공유하지 않는다.
- **설정 왕복** 기존 stdio `env`의 리터럴은 GET에서 가린다. PUT에서는 서버 ID와 실행 대상이 같은 경우에만 변경하지 않은 값을 보존한다. 삭제와 교체를 명시적으로 구분한다. 설정 화면 자동 저장과 Raw JSON 편집에서 마스킹 문자열이 비밀값으로 저장되지 않아야 한다.

## OAuth 로그인과 갱신

### SDK를 사용할 경계

[go.mod](../../go.mod)에 고정된 Go SDK v1.7.0의 [인증 패키지](https://pkg.go.dev/github.com/modelcontextprotocol/go-sdk@v1.7.0/auth)와 [Streamable HTTP 구현](https://github.com/modelcontextprotocol/go-sdk/blob/v1.7.0/mcp/streamable.go)을 기준으로 한다. Q는 MCP 전송과 프로토콜 파싱을 재사용하고, 로그인 시작 시점과 저장소 및 재시도 정책을 관리한다.

| 확인한 SDK 동작 | Q에서 맡을 일 |
|---|---|
| `OAuthHandler.TokenSource`로 토큰을 넣는다. POST에서 401/403 뒤 `Authorize`가 성공하면 같은 요청을 한 번 재전송한다. `invalid_grant`일 때 헤더 없이 진행할 수 있다. | 로그인 전용 연결과 실제 도구 실행을 분리한다. 실행 중에는 인증 실패를 상태로 바꾸고 `Authorize`에서 오류를 반환한다. 응답 본문은 닫는다. 갱신 실패 시 인증 없는 호출도 전송 전에 차단한다. |
| [AuthorizationCodeHandler](https://github.com/modelcontextprotocol/go-sdk/blob/v1.7.0/auth/authorization_code.go)는 `AuthorizationCodeFetcher`, `InitialTokenSource`, `NewTokenSource`를 제공한다. 등록 옵션을 동시에 지정하면 CIMD를 먼저 시도하며, 메타데이터가 없을 때 과거 규격으로 대체할 수 있다. | 선택한 등록 방식 하나만 넘긴다. 탐색 결과를 엄격하게 검증할 수 없는 경로는 [oauthex](https://pkg.go.dev/github.com/modelcontextprotocol/go-sdk@v1.7.0/oauthex)와 [oauth2](https://pkg.go.dev/golang.org/x/oauth2@v0.36.0)로 구성한 Q 전용 핸들러로 처리한다. SDK의 `internal` 패키지에는 의존하지 않는다. |
| SDK는 토큰 소스를 제공하지만 Q의 작업 세션별 영구 저장과 복원은 담당하지 않는다. `x/oauth2` v0.36.0의 기본 갱신 요청은 최초 교환의 추가 인자를 그대로 복사하지 않는다. | SDK 연결 취소 후에도 유효한 세션 수명으로 토큰 소스를 관리한다. 교환과 갱신에서 대상 `resource`가 유지되는지 테스트하고 필요한 경우 갱신 요청을 직접 구성한다. |

### 사용자가 연결하는 순서

1. **서버 선택** — 저장된 설정에서 사용자가 로그인을 누른다. 시작, 자동 저장, 재시도, 모델의 도구 호출에서는 브라우저를 열지 않는다. 아직 토큰이 없는 서버는 `auth_required`에 머문다. 로그인은 앱 수명에 묶인 별도 작업으로 시작한다. 최초 대기 상한은 5분으로 제안하며 기존 15초 연결 제한과 구분한다.
2. **인증 서버 탐색** — 부작용 없는 연결 요청의 401 응답에서 `WWW-Authenticate`의 `resource_metadata`를 우선 사용한다. 없으면 MCP 경로를 포함한 well-known 주소, 호스트 루트 순으로 [보호 리소스 메타데이터](https://www.rfc-editor.org/rfc/rfc9728.html)를 찾는다. 리소스가 대상과 일치하는지 검사하고 `authorization_servers` 중 설정한 발급자를 선택한다. [탐색 규칙](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization/authorization-server-discovery)에 따라 RFC 8414와 OIDC Discovery 모두 지원한다. 발급자 URL은 끝 슬래시까지 정확하게 비교한다. 필수 정보가 없을 때 임의로 인가·토큰 주소를 만들지 않는다.
3. **등록 방식과 권한 결정** — [클라이언트 등록 규칙](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization/client-registration)에 따라 사전 등록 정보를 우선한다. 이후 Q가 공개 HTTPS 클라이언트 메타데이터 문서(CIMD)를 운영할 수 있을 때 자동 등록 범위를 넓힌다. 등록 정보가 없고 발급자가 등록 주소를 제공하면 공개 클라이언트를 동적으로 등록한다. 최초 scope는 401이 요구한 값, 없으면 리소스 메타데이터의 `scopes_supported`, 둘 다 없으면 생략한다. 사용자에게 서버·발급자·요청 권한을 보여 준다.
4. **브라우저 승인** — [MCP 보안 요구사항](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization/security-considerations)에 따라 발급자 메타데이터에서 PKCE `S256` 지원을 먼저 확인한다. 매 시도마다 무작위 `state`와 verifier를 만들고 발급자·서버·설정 세대·리다이렉트 URI와 메모리에 묶는다. [RFC 8252](https://www.rfc-editor.org/rfc/rfc8252.html)에 따라 시스템 브라우저와 임시 루프백 리스너를 사용한다. 리스너를 먼저 열고 등록된 경로와 일치하는 URI를 보낸다. 예시는 `http://127.0.0.1:{port}/mcp/callback`이다. 원격 브라우저와 Q가 다른 호스트에 있을 때는 이 방식의 로그인 지원 범위를 명시하고 중단한다.
5. **콜백과 교환** — 요청의 Host, 경로, 일회성 `state`, 유효 시간과 설정 세대를 검증한다. 성공과 오류 모두 `iss`가 있으면 기록한 발급자와 그대로 비교하고 발급자가 지원을 선언했는데 누락되면 거절한다. 검증 전에는 코드를 교환하거나 외부 오류 내용을 표시하지 않는다. 인가 요청과 토큰 요청에 [RFC 8707](https://www.rfc-editor.org/rfc/rfc8707.html)의 `resource`를 넣는다. 완료·거절·취소·시간 초과·앱 종료 시 리스너와 일회성 값을 폐기한다.
6. **도구 공개** — 새 토큰으로 해당 서버만 연결하고 `ListTools`가 성공하면 세션과 도구를 함께 게시한다. 연결 실패와 로그인 실패를 구분한다. 인증된 도구도 [기존 승인 정책](../adr/0003-tools-approval-gate-and-browser-control.md)과 캐릭터별 도구 접근 제한을 그대로 적용한다.

### 토큰 수명과 장애 복구

- **저장** — 1차 OAuth는 메모리에서만 유지한다. 이후 운영체제 자격 증명 저장소를 연결한다. Windows 자격 증명 관리자, macOS Keychain, Linux Secret Service를 각 플랫폼에서 검증한 뒤 지원한다. 저장소가 잠겼거나 없는 환경은 세션 한정임을 표시한다. 평문 파일이나 브라우저 저장소로 대체하지 않는다.
- **격리** — 저장 키에는 작업 세션의 안정적인 식별자, MCP 서버 ID, 리소스 URI, 발급자, 클라이언트 ID를 포함한다. 권한과 만료 정보는 토큰과 함께 관리한다. URL·발급자·클라이언트·인증 방식이 바뀌면 이전 연결과 대기 중 로그인을 무효화한다. 삭제·로그아웃 시 저장값을 지우고 뒤늦게 끝난 갱신이 값을 되살리지 못하게 한다.
- **갱신** — 안전하게 저장할 수 있고 발급자가 지원할 때만 `offline_access`를 요청한다. refresh token이 발급되지 않아도 로그인은 성공할 수 있다. 만료 전 같은 계정의 동시 갱신은 한 번만 수행한다. 회전된 토큰은 한 묶음으로 교체한다. 앱 재시작 후에도 새 토큰만 사용한다. `invalid_grant`는 재로그인으로 전환하고, 일시적 네트워크 오류에서는 저장값을 지우지 않는다. [OAuth 보안 권고](https://www.rfc-editor.org/rfc/rfc9700.html)를 따른다.
- **권한 부족** — 401은 재인증 필요, 403의 `insufficient_scope`는 기존 권한과 추가 요구 권한을 함께 표시하고 사용자 동의 후 재인가한다. 일반 403은 접근 거절로 끝낸다. 로그인 후 연결·목록 조회만 한 번 다시 시도한다. `tools/call`은 자동 재실행하지 않는다. 실행 결과가 불명확한 경우 사용자에게 확인이 필요하다고 알린다.
- **네트워크 경계** — [MCP 보안 지침](https://modelcontextprotocol.io/docs/2026-07-28/tutorials/security/security_best_practices)에 따라 외부에서 전달된 메타데이터·토큰·등록 URL은 별도 검증한다. HTTPS와 승인한 목적지만 허용하고 DNS 조회 및 실제 연결 시점에 루프백, 사설망, 링크 로컬, 클라우드 메타데이터 접근을 차단한다. 리다이렉트는 기본 차단한다. 사용자가 직접 지정한 로컬 MCP 주소가 탐색 URL의 허용 범위를 넓히지 않게 한다.

## 구현 단위와 완료 조건

### 1단계 · 설정, 정적 인증, 상태 조회

- [설정 구조](../../pkg/app/config/config.go)와 [웹 타입](../../web/src/client/types.ts)에 선택형 `auth`를 추가한다. [설정 화면](../../web/src/features/settings/components/ToolsAndMcpTab.tsx)에서 전송 방식별 입력을 분리하고, 잘못된 조합은 저장 전에 표시한다. 환경변수 실제 값을 프런트엔드로 보내지 않는다.
- [MCP 연결부](../../pkg/task/mcp_browser.go)에서 HTTP 클라이언트 생성을 분리한다. `MCPManager`가 서버별 상태와 세션을 소유하고, [앱 재구성](../../pkg/app/app.go)은 변경된 서버만 교체한다. 서버별 설정 세대를 확인한 뒤 최신 결과만 게시한다. 삭제·비활성·인증 변경 시 이전 도구의 신규 호출을 막고, 진행 중 호출은 제한 시간 안에 정리한다.
- [관리 API](../../pkg/app/http.go)와 [웹 클라이언트](../../web/src/client/api.ts)에 아래 인터페이스를 추가한다. 모든 경로는 Q의 기본 관리 리스너에서만 제공한다. Mobile Web과 LLM Gateway에는 등록하지 않는다. 환경변수 참조와 목적지 변경 권한이 함께 있으면 임의 서버에 비밀값을 보낼 수 있다. 기존 `PUT /api/v1/config`의 MCP 수정과 아래 관리 작업 모두에 로컬 요청, Host, Origin, 위조 요청 방지 검사를 적용한다. 변경 요청은 클라이언트가 보내는 임의 URL 대신 저장된 서버 ID만 받는다.

| 단계 | 제안 API | 동작 |
|---|---|---|
| 1 | `GET /api/v1/mcp/servers` | 서버별 ID, 전송 방식, 인증 방식, 상태, 도구 수, 안전한 오류 코드와 복구 방법을 반환한다. |
| 1 | `POST /api/v1/mcp/servers/{id}/reconnect` | 해당 서버의 설정·환경변수를 다시 읽고 연결 및 목록 조회만 수행한다. |
| 2 | `POST /api/v1/mcp/servers/{id}/login` | 명시적 로그인 또는 추가 권한 승인을 시작한다. 202로 반환하고 진행 상태는 목록 API로 확인한다. 중복 클릭은 같은 작업으로 처리한다. |
| 2 | `POST /api/v1/mcp/servers/{id}/cancel` | 진행 중 로그인과 임시 콜백 리스너를 취소한다. |
| 2 | `POST /api/v1/mcp/servers/{id}/logout` | 해당 서버의 로컬 인증 상태와 도구를 제거한다. 발급자 측 동의 철회와 구분해 안내한다. |

**완료 조건** — 무인증 HTTP와 stdio 회귀 테스트, 세 정적 방식의 실제 헤더 확인, 설정 저장 후 재조회, 서버별 재연결과 폐기 테스트가 통과한다. 인증 실패는 다른 서버의 도구 목록에 영향을 주지 않는다.

### 2단계 · OAuth 로그인과 세션 내 갱신

- [Go SDK의 OAuthHandler](https://pkg.go.dev/github.com/modelcontextprotocol/go-sdk@v1.7.0/auth#OAuthHandler) 경계에 로그인 전용 처리기와 실행용 정책을 연결한다. 브라우저 열기, 콜백 수신, 작업 취소는 앱이 소유한다. `pkg/task`에 데스크톱 UI 의존성을 추가하지 않는다.
- 화면에서 `disabled`, `connecting`, `connected`, `missing_secret`, `auth_required`, `authorizing`, `insufficient_scope`, `error`를 구분한다. 로그인 중일 때만 상태를 주기적으로 조회하고 완료·취소·화면 종료 시 조회를 멈춘다. 설정 저장과 로그인 시작을 별도로 처리한다.
- **완료 조건** — 로컬 테스트 발급자에서 최초 동의, 취소, 만료와 갱신, 추가 권한 동의, 로그아웃을 재현한다. 도구 호출 도중 인증이 만료돼도 사용자 의사 없이 같은 도구가 두 번 실행되지 않는다.

### 3단계 · 영구 저장과 호환성 확대

- 운영체제 저장소 어댑터를 앱에서 주입한다. 계정 교체, 작업 세션 간 격리, 저장 실패와 재시작 복원을 검증한다. CIMD 호스팅은 실제 지원 대상이 정해지면 별도 검증한다.
- **완료 조건** — 지원 플랫폼별로 정상 복원과 저장소 사용 불가 경로를 모두 확인한다. 로그인 복원에 실패해도 Q가 기동되고 사용자가 서버별로 재인증할 수 있다.

## 검증과 배포

| 검증 위치 | 반드시 재현할 사례 |
|---|---|
| `pkg/app/config` | 기존 v2 설정 읽기, Raw JSON 왕복, 등록되지 않은 인증 방식, 중복·금지 헤더, 빈 환경변수와 삭제·마스킹 처리 |
| `pkg/task` | `httptest` TLS 서버로 초기화·목록·호출·재연결·종료 헤더 확인. 두 번째 서버와 리다이렉트 목적지에서 인증 헤더 수신 0건. 인증 정보가 없으면 외부 요청 0건 |
| OAuth 통합 | 401 헤더 및 well-known 두 경로, OIDC 대체 탐색, 발급자·리소스 불일치, S256 미지원, 변조·재사용 콜백, 동시 갱신 1회, refresh token 회전·미발급·폐기, 403 뒤 도구 재실행 0회 |
| `pkg/app` | 로그인 대기 중 설정 교체·삭제·종료, 다른 서버의 호출 유지, 사용자 취소 뒤 늦은 콜백 폐기, 모바일·Gateway 경로 차단, 외부 Origin 설정 변경 차단 |
| 웹과 데스크톱 | 인증 방식별 입력과 저장, 서버별 오류 복구, 자동 저장 중 브라우저 실행 0회, 실제 시스템 브라우저에서 승인 후 도구 목록 갱신 |
| 비밀값 누출 | 테스트용 고유 문자열을 사용해 설정 응답, health, 로그, SSE, 도구 오류, 모델 입력, Loom 아티팩트에서 인증 헤더·코드·토큰·비밀번호가 검출되지 않음을 확인 |

기본 검증 명령은 `go test -count=1 ./pkg/app/... ./pkg/task/...`, `go -C desktop test ./...`, `pnpm --dir web typecheck`, `pnpm --dir web test`다. 동시성 테스트는 지원되는 환경에서 `go test -race ./pkg/task/... ./pkg/app/...`로 추가 검증한다. 실제 외부 서버 검증은 전용 테스트 자격 증명과 읽기 전용 도구로 한정한다.

**배포와 복구** — 각 단계에서 [설정](./config-and-storage.md), [관리 API](./api-and-events.md), [런타임](./runtime-and-tools.md) 문서를 실제 제공 범위만큼 갱신한다. 장애가 나면 해당 MCP 서버를 비활성화하고 인증 작업을 취소한다. v2.5.0의 [설정 파서](../../pkg/app/config/config.go)는 알 수 없는 필드를 거절한다. 다운그레이드 전에 인증이 필요한 MCP 항목을 비활성화하고 새 필드를 제거한 뒤 이전 버전의 파서로 검증한다. 구현 완료 또는 MCP 사양·SDK 변경 시 본 계획의 상태와 검증 결과를 다시 기록한다.
