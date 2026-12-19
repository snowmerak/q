# 구현 스펙: 설정(`config.json`) · RDB 스키마 · `pkg/storage` 계약

- **작성일:** 2026-11-28
- **대상 범위:** `pkg/app/config`, `pkg/domain`, `pkg/storage` (M1~M4)
- **관련 문서:** [PRD](../prd.md), [Blueprint](../blueprint.md), [ADR-0001](../adr/0001-storage-authority-and-hybrid-search.md)

---

## 1. 전역 데이터 디렉터리 (`--data-dir` / `Q_DATA_DIR`)

코어 엔진은 단일 전역 데이터 디렉터리 아래 모든 로컬 상태를 보관한다. 경로 우선순위는 `--data-dir` CLI 플래그 → `Q_DATA_DIR` 환경변수 → OS 기본 사용자 경로(`~/.q`) 순이다.

```text
<data-dir>/
├── instance.lock                 # 단일 인스턴스 기동 가드 (OS 파일 락 + owner PID/시각 메타)
├── config.json                   # 전역 설정 (fsnotify 감시 대상)
├── q.sqlite                      # SQLite 선택 시 기본 DB 파일 (WAL/SHM 포함)
├── index/                        # Bleve + HNSW 선택 시 로컬 인덱스
│   ├── current.json              # 활성 세대 ID, embedding_model, dimensions, prefix 해시
│   └── generations/
│       └── <generation-id>/
│           ├── bleve/            # Bleve BM25 디렉터리
│           ├── vectors.hnsw      # HNSW 벡터 그래프
│           ├── vectors.ids.json  # HNSW 내부 노드 ID <-> record_id 매핑
│           └── state.json        # 마지막 적용 outbox seq / 문서 수 / 리비전
├── blobs/
│   ├── loom/                     # 불변 Loom 아티팩트 본문 (<sha256-32hex>)
│   └── media/                    # 업로드 이미지/첨부 파일
└── logs/
    └── q.jsonl                   # 순환 JSONL 진단 로그
```

---

## 2. `config.json` 스키마 및 리로드 계약

- **포맷:** 단일 JSON 파일 (`strictjson` 검증; 알 수 없는 키 거절).
- **시크릿 원칙:** API 키·DB 비밀번호·S3 시크릿은 JSON에 평문으로 저장하지 않는 것을 기본으로 하고 `*_env` 환경변수 이름만 저장한다(단, 로컬 전용 편의를 위한 직접 필드가 필요할 경우에도 공개 HTTP API `/api/v1/config` 응답에서는 항상 마스킹/생략한다).
- **Hot-Reload (`fsnotify` + 1초 폴백):**
  - 파일 변경 시 디바운스 후 파싱·검증을 수행한다. 유효하지 않은 JSON이면 로그만 남기고 직전 정상 설정을 유지한다.
  - 런타임 즉시 반영 가능: `llm.providers`, `llm.roles`, `decisions`, `embeddings`, `tools.approval_mode`, `tools.tool_overrides`, `tools.browser_control`, `tools.mcp_servers`.
  - 재시작 필요(로그에 경고 후 보류): `server.listen`, `storage.rdb`, `storage.blob` 변경. (`storage.search` 변경은 백그라운드 어댑터 교체 후 필요 시 재색인을 트리거한다.)

<a id="gateway"></a>

### OpenAI 호환 게이트웨이

Q Desktop과 `q serve`는 작업 세션별로 `server.gateway.enabled`가 켜진 경우에만 별도 HTTP 포트를 연다. **Settings → Storage & Server → OpenAI-compatible Gateway**에서 설정한다. 기본 주소는 `127.0.0.1:17072`다. 여러 세션을 동시에 실행할 때는 서로 다른 포트를 지정한다.

- `no_auth`의 기본값은 `false`다. 이때 활성화하려면 키가 하나 이상 필요하며 요청에 `Authorization: Bearer <key>`를 넣어야 한다. **Generate key**로 만든 키를 복사한 뒤 **Add key**로 등록한다. 설정에는 `api_key_hashes`에 각 키의 SHA-256 해시만 소문자 16진수로 저장한다. **Revoke**로 인증 모드의 마지막 키를 폐기하면 게이트웨이도 꺼진다.
- `no_auth: true`를 지정하면 키가 없어도 요청을 허용한다. 이 포트에 접근할 수 있는 누구나 활성 provider를 사용하고 비용을 발생시킬 수 있다. 외부 접근이 필요하다면 신뢰할 수 있는 네트워크에서만 사용한다.
- 클라이언트의 기본 URL은 `http://127.0.0.1:17072/v1`이다. `GET /v1/models`에서 조회한 `prefix/model`을 사용한다. 모델 상세 조회와 `POST /v1/chat/completions`, `POST /v1/responses`, `POST /v1/embeddings`를 제공한다. Q 관리 API와 ChatGPT 계정 관리 경로는 공개하지 않는다.
- `GET /v1/models`와 모델 상세 조회에서 `capabilities.decisions`가 `true`인 모델은 판단 요청을 지원한다. 같은 ID를 사용하는 채팅 모델과 판단 모델은 한 번만 표시한다. `GET /v1/decisions/models`에서 판단 모델 목록과 기본 모델을 조회한다. `POST /v1/decisions`는 같은 인증 설정을 사용하며, 세션의 `decisions`에 지정한 모델과 필터를 통과한 모델을 지원한다. 모델을 생략하면 `default_model_id`를 사용한다. 스트리밍은 지원하지 않는다. [요청 예시](../../README.md#decisions)
- 설정 저장 또는 파일 변경 감지 후 키와 provider 변경은 새 요청부터 반영한다. 포트를 바꾸거나 공유를 끄면 기존 연결도 닫는다. 새 주소에 바인딩하지 못하면 공유가 중단되며 기본 서버의 `GET /api/v1/health` 응답 중 `gateway.error`에 원인이 표시된다.
- `q gateway start`는 내장 서버의 자동 시작 설정인 `enabled`와 무관하게 같은 세션의 설정 파일을 읽고 변경을 감시한다. `--host`, `--port`, `--no-auth`(별칭 `--no_auth`)로 값을 덮어쓸 수 있다. `--api-key-env NAME`은 저장된 인증 설정과 관계없이 해당 환경변수의 키만 허용하며 `--no-auth`와 동시에 사용할 수 없다. 세션은 `--data-dir`과 `--work-session`으로 선택한다.

### 2.1 `config.json` 전체 스키마 예시

```json
{
  "version": 2,
  "server": {
    "listen": "127.0.0.1:17070",
    "open_browser": false,
    "gateway": {
      "enabled": false,
      "listen_ip": "127.0.0.1",
      "port": 17072,
      "no_auth": false,
      "api_key_hashes": []
    },
    "cors_origins": []
  },
  "storage": {
    "rdb": {
      "driver": "sqlite",
      "sqlite_path": "q.sqlite",
      "dsn_env": "Q_RDB_DSN"
    },
    "search": {
      "driver": "bleve",
      "opensearch": {
        "endpoint": "http://127.0.0.1:19200",
        "index_prefix": "q",
        "username": "",
        "password_env": "Q_OPENSEARCH_PASSWORD",
        "bearer_token_env": "Q_OPENSEARCH_TOKEN",
        "timeout_ms": 15000
      }
    },
    "blob": {
      "driver": "local",
      "max_upload_bytes": 20971520,
      "loom_max_artifact_bytes": 67108864,
      "loom_max_store_bytes": 268435456,
      "s3": {
        "endpoint": "",
        "bucket": "",
        "region": "",
        "access_key_env": "Q_S3_ACCESS_KEY",
        "secret_key_env": "Q_S3_SECRET_KEY"
      }
    }
  },
  "llm": {
    "model_cache_refresh_interval": "15m",
    "model_cache_refresh_timeout": "10s",
    "providers": [
      {
        "id": "local",
        "type": "openai-compatible",
        "prefix": "local",
        "enabled": true,
        "base_url": "http://127.0.0.1:11888/v1",
        "api_key_env": ""
      }
    ],
    "roles": {
      "chat_model": "local/default",
      "memory_model": "local/default",
      "recall_planner_model": "local/default",
      "subagent_model": "local/default"
    }
  },
  "decisions": {
    "providers": [
      {
        "id": "default",
        "protocol": "openai",
        "base_url": "http://127.0.0.1:18181/v1",
        "api_key_env": "",
        "timeout_ms": 120000
      }
    ],
    "models": [
      {
        "id": "default-decision",
        "provider_id": "default",
        "model": "default-decision",
        "context_window": 32768
      }
    ],
    "default_model_id": "default-decision"
  },
  "embeddings": {
    "enabled": true,
    "base_url": "http://127.0.0.1:1234/v1",
    "api_key_env": "",
    "model": "text-embedding-embeddinggemma-2",
    "revision": "embeddinggemma-2-v1",
    "dimensions": 768,
    "query_prefix": "task: search result | query: ",
    "document_prefix": "title: none | text: ",
    "timeout_ms": 15000
  },
  "tools": {
    "approval_mode": "auto-detection",
    "tool_overrides": {
      "remove_path": "request",
      "run_command": "auto-detection",
      "read_file": "bypass"
    },
    "allowed_roots": [],
    "command_timeout_ms": 120000,
    "max_delegation_depth": 2,
    "browser_control": {
      "enabled": true,
      "preferred": "cdp-q-driver",
      "drivers": {
        "cdp-q-driver": {
          "command": "",
          "args": ["cdp"]
        },
        "ego-browser": {
          "command": "ego-browser",
          "args": []
        }
      }
    },
    "mcp_servers": []
  }
}
```

> [!NOTE]
> `storage.rdb.driver`는 `"sqlite" | "postgres" | "mysql"` 중 하나이며, `postgres`/`mysql` 선택 시 `dsn_env`에 지정된 환경변수에서 DSN을 읽는다. `tools.browser_control.drivers.cdp-q-driver.command`가 빈 문자열이면 현재 실행 파일(`q`)의 `cdp` 서브커맨드(`pkg/cdp`)를 사용한다.

---

### 폴백 그룹

**Settings → Models & Roles → Fallback Groups**에서 모델 후보를 순서대로 지정한다. 아래 예시는 Q의 `config.json`에서 `llm` 안에 추가할 항목이다. 독립 게이트웨이 설정에서는 최상위에 넣는다. `first`와 `second`는 구성한 공급자 접두사로 바꾼다.

```json
{
  "model_groups": {
    "heavy": {
      "candidates": [
        { "model": "first/alpha", "timeout": "45s", "reasoning_effort": "high" },
        { "model": "second/beta", "timeout": "90s" }
      ]
    }
  }
}
```

`group:heavy`를 기본 대화 모델이나 API 요청의 `model`로 지정한다. 각 후보는 실제 공급자 모델이어야 하고, 같은 그룹에서 중복될 수 없다. `timeout`을 비우면 개별 제한 시간을 추가하지 않는다. `reasoning_effort`는 지정한 후보에만 적용하며 생략 시 요청값을 유지한다.

- 비활성 공급자나 초기화되지 않은 공급자는 건너뛴다. 후보 요청 시간 초과 또는 HTTP 5xx에서 다음 후보를 시도한다. HTTP 4xx(429 포함), 사용자 취소, 입력 오류는 그대로 반환한다. 첫 스트리밍 이벤트를 받은 뒤에는 다른 후보로 재시도하지 않는다.
- 한 모델이 그룹 요청에서 일시적 오류를 세 번 누적하면 30초간 건너뛴다. 이후 한 번의 시험 요청이 성공하면 다시 사용한다. 이 상태는 게이트웨이 인스턴스별이며 개별 모델 직접 호출에 적용하지 않는다.
- 다른 후보로 전환할 때 이전 공급자의 대화 ID와 세션 헤더를 전달하지 않는다. 후속 요청에서 같은 모델로 이어가려면 [응답 모델 정보](./api-and-events.md#응답-모델-정보)의 `actual_model`을 사용한다. 폴백 시 입력 내용이 다른 공급자에도 전송될 수 있다.

### MCP 서버 인증

`tools.mcp_servers[]`의 HTTP 서버는 `auth`를 생략하거나 `{"type":"none"}`으로 두면 기존처럼 연결한다. 인증을 설정할 때는 사용자 정보, 쿼리, 프래그먼트가 없는 HTTPS 주소를 사용한다.

| `auth.type` | 환경변수 방식 (기본값 또는 `source: "env"`) | OS 자격 증명 저장소 방식 (`source: "keyring"`) |
|---|---|---|
| `bearer` | `token_env`에 환경변수 이름 지정 | **Save credentials**에서 토큰 입력 |
| `basic` | `username_env`, `password_env` | 사용자 이름과 비밀번호 입력 |
| `headers` | `headers_env`에 `{"X-API-Key":"Q_API_KEY"}`처럼 헤더와 환경변수 이름 지정 | `header_names`에 헤더 이름 목록을 지정하고 각 값 입력 |

예를 들어 `"auth":{"type":"bearer","source":"keyring"}`을 저장한 뒤 **Settings → Tools & MCP**에서 토큰을 저장한다. 환경변수 방식은 Q 프로세스에서 읽으므로 운영체제에서 값을 바꾼 후 Q 재시작이 필요할 수 있다.

OAuth는 `"auth":{"type":"oauth"}`로 설정한다. **Settings → Tools & MCP**에서 HTTPS 서버 주소를 입력하고 **OAuth · PKCE → Sign in**을 누른다. 로그인 대기 시간은 최대 5분이다.

- Q는 서버의 보호 리소스 메타데이터에서 발급자를 찾는다. 후보가 여러 개면 사용할 발급자를 선택한다. **OAuth settings**에서 `issuer`를 지정하면 서버가 광고한 목록과 일치해야 한다.
- `client_id`를 비워 두면 로그인 시 [동적 클라이언트 등록](https://www.rfc-editor.org/rfc/rfc7591)을 시도한다. 등록된 공개 클라이언트 ID가 있으면 직접 입력할 수 있다. 발급자는 PKCE S256과 `http://127.0.0.1:{port}/mcp/callback`을 지원해야 한다. 로그인 성공 후 발급자, 클라이언트 ID, 등록 포트가 토큰과 함께 저장된다. 재로그인 시 이전 포트를 사용할 수 있으면 등록을 재사용한다.
- 보호 리소스 메타데이터는 MCP 서버와, 등록·토큰 주소는 발급자와 출처가 같아야 한다. 브라우저 로그인 주소는 발급자와 같은 출처 또는 포트가 같은 HTTPS 등록 도메인까지 허용한다. 예를 들어 `api.example.org`는 `example.org`에서 로그인할 수 있다. 탐색·등록·토큰 교환에는 공용 HTTPS 주소만 허용한다.

정적 비밀값과 OAuth 토큰은 OS 저장소의 `snowmerak.q.mcp` 서비스에서 데이터 디렉터리, 서버 ID, URL, 인증 설정 조합별로 분리한다. 이 조합을 변경하거나 서버를 제거하면 기존 항목 삭제를 시도한다. 비활성화만 하면 보존한다. OAuth 토큰이 너무 크면 갱신 토큰만 보관하며 저장 자체가 실패하면 현재 세션에서만 유지한다. 정적 비밀값 저장이 실패하면 오류를 표시한다. **Sign out**은 Q에 저장한 인증 정보를 삭제한다. 외부 서비스의 앱 권한 철회는 별도다.

stdio는 기존 `env`를 지원한다. `{"API_KEY":"$Q_API_KEY"}`와 같은 참조를 권장한다. 기존 리터럴 값은 디스크에 남으며 설정 조회에서 가린다. 마스킹된 값을 다시 저장할 때는 서버 ID, 전송 방식, 명령, 인자, 환경변수 이름이 모두 같아야 한다. 키 삭제는 값 삭제로 처리한다.

## 3. RDB 핵심 테이블 논리 스키마 (SQLite / PostgreSQL / MySQL 공통)

### 3.1 공통 타입·규칙
- **PK/FK ID:** UUID/ULID 문자열(`TEXT` / `VARCHAR(64)`).
- **타임스탬프:** UTC Unix milliseconds (`BIGINT`).
- **JSON 컬럼:** 도메인 구조체/메타데이터는 Go 측에서 정규화 직렬화해 저장(SQLite `TEXT`, PostgreSQL `JSONB`, MySQL `JSON`).
- **낙관적 동시성:** 주요 가변 엔티티(`personas`, `characters`, `rooms`)는 `version BIGINT NOT NULL DEFAULT 1`을 가지며, 수정 시 `WHERE id = ? AND version = ?`로 검사한다.
- **마이그레이션:** `schema_migrations (version INT PRIMARY KEY, applied_at BIGINT NOT NULL)` 테이블로 관리.

### 3.2 테이블 목록 (14개)

1. **`personas`**
   - `id` (PK), `name`, `description`, `avatar_artifact_id`, `is_default` (`BOOLEAN`), `version`, `created_at`, `updated_at`, `deleted_at`
2. **`characters`**
   - `id` (PK), `name`, `avatar_artifact_id`, `personality`, `background`, `appearance`, `initial_values_json` (string[]), `initial_state_json`, `model_prefs_json` (primary/memory/recall/reasoning), `approval_policy_override`, `tool_access_json` (SQL NULL 또는 JSON null이면 전체 허용), `version`, `created_at`, `updated_at`, `deleted_at`
3. **`rooms`**
   - `id` (PK), `title`, `mode` (`"direct"` | `"group"`), `persona_id` (FK→`personas`), `persona_snapshot_json`, `approval_mode_override`, `model_overrides_json`, `max_turns_per_input` (`INT`), `context_version` (`BIGINT`), `version`, `created_at`, `updated_at`, `deleted_at`
4. **`room_members`**
   - `room_id` (PK part, FK→`rooms`), `character_id` (PK part, FK→`characters`), `character_snapshot_json`, `base_speed` (`INT`), `actor_state_json` (현재 `valence`/`activation`/`stressed`, `relationships`, 압축 메모, `actor_values_json`, `values_revision`), `active` (`BOOLEAN`), `joined_at`
5. **`turns`**
   - `id` (PK), `room_id` (FK→`rooms`), `request_id` (`VARCHAR(128)`), `input_hash` (`VARCHAR(64)`), `status` (`"running"` | `"awaiting_approval"` | `"awaiting_user"` | `"completed"` | `"cancelled"` | `"failed"`), `checkpoint_json`, `error_code`, `error_message`, `created_at`, `updated_at`, `completed_at`
   - **인덱스:** `UNIQUE (room_id, request_id)`
6. **`messages`**
   - `id` (PK), `room_id` (FK→`rooms`), `turn_id` (FK→`turns`), `seq` (`BIGINT`), `role` (`"user"` | `"character"` | `"system"`), `author_id` (`persona_id` or `character_id`), `author_name`, `content`, `subtext` (비공개 행간, UI/타 캐릭터 비노출), `observed_by_json` (`string[]`), `location_tag`, `metadata_json`, `created_at`
   - **인덱스:** `UNIQUE (room_id, seq)`
7. **`tool_invocations`**
   - `id` (PK), `turn_id` (FK→`turns`), `room_id`, `actor_id`, `call_id`, `tool_name`, `tool_source` (`"builtin"` | `"mcp"` | `"browser"` | `"subagent"`), `args_json`, `gate_mode` (`"bypass"` | `"auto-detection"` | `"request"`), `decision_reason`, `status` (`"pending_approval"` | `"approved"` | `"rejected"` | `"running"` | `"completed"` | `"failed"` | `"cancelled"`), `result_summary`, `artifact_id` (FK→`artifacts`, nullable), `error_message`, `created_at`, `updated_at`
8. **`user_questions`**
   - `id` (PK), `turn_id` (FK→`turns`), `room_id`, `actor_id`, `prompt`, `choices_json`, `allow_freeform` (`BOOLEAN`), `status` (`"pending"` | `"answered"` | `"cancelled"`), `answer_text`, `created_at`, `answered_at`
9. **`memories`**
   - `id` (PK), `room_id` (FK→`rooms`), `owner_id` (`character_id` or `"room"`), `source_turn_id`, `kind` (`"episodic"` | `"fact"` | `"value_history"`), `content`, `observed_by_json`, `occurred_at` (`BIGINT`), `pinned` (`BOOLEAN`), `status` (`"active"` | `"superseded"` | `"deleted"`), `revision` (`BIGINT`), `embedding_model`, `embedding_dim` (`INT`), `embedding_blob` (`BLOB`/`BYTEA`, 재색인용 원문 벡터 캐시), `created_at`
10. **`value_jobs`**
    - `id` (PK), `room_id`, `character_id`, `source_turn_id`, `base_values_revision` (`BIGINT`), `candidates_json`, `status` (`"queued"` | `"running"` | `"completed"` | `"failed"`), `attempts` (`INT`), `last_error`, `next_run_at`, `created_at`, `updated_at`
11. **`knowledge_docs`**
    - `id` (PK), `scope` (`"global"` | `"room:<id>"` | `"character:<id>"`), `title`, `source_uri`, `media_type`, `content`, `content_sha256`, `revision` (`BIGINT`), `status` (`"active"` | `"deleted"`), `created_at`, `updated_at`
12. **`knowledge_chunks`**
    - `id` (PK), `doc_id` (FK→`knowledge_docs`), `doc_revision` (`BIGINT`), `chunk_ordinal` (`INT`), `char_offset` (`INT`), `text`, `embedding_model`, `embedding_dim` (`INT`), `embedding_blob` (`BLOB`/`BYTEA`)
13. **`index_outbox`**
    - `seq` (`BIGINT` 자동 증가 PK), `entity_type` (`"message"` | `"memory"` | `"knowledge_chunk"`), `entity_id`, `op` (`"upsert"` | `"delete"`), `revision` (`BIGINT`), `payload_json`, `status` (`"pending"` | `"embedding_retry"` | `"done"` | `"dead"`), `attempts` (`INT`), `next_attempt_at`, `last_error`, `created_at`
14. **`artifacts`**
    - `id` (PK, 32-hex), `kind` (`"loom"` | `"media"`), `media_type`, `byte_size` (`BIGINT`), `sha256`, `blob_key`, `source_meta_json`, `pinned` (`BOOLEAN`), `created_at`, `last_accessed_at`

---

## 4. `pkg/storage` Go 포트 인터페이스 계약

### 4.1 안정 오류 센티넬 (`pkg/storage`)
어댑터 구현(`sqlite`, `postgres`, `mysql`, `bleve`, `opensearch`, `localfs`, `s3`)은 드라이버 내부 오류를 그대로 노출하지 않고 아래 센티넬 에러를 wrap해 반환해야 한다.

- `ErrNotFound` — 대상 리소스 없음 (`HTTP 404`)
- `ErrAlreadyExists` — 중복 키 또는 이미 존재하는 리소스 (`HTTP 409`)
- `ErrConflict` — `version` 불일치, `request_id` 입력 해시 불일치 (`HTTP 409`)
- `ErrInvalidInput` — 잘못된 스코프, 차원 불일치, 빈 ID (`HTTP 400`)
- `ErrUnavailable` — Search/임베딩/외부 저장소 일시 불능 (`HTTP 503`)

### 4.2 핵심 Go 인터페이스 시그니처 (기준안)

```go
package storage

type RDBStore interface {
	Tx(ctx context.Context, fn func(tx RDBTx) error) error
	Personas() PersonaRepo
	Characters() CharacterRepo
	Rooms() RoomRepo
	Turns() TurnRepo
	Messages() MessageRepo
	Tools() ToolInvocationRepo
	Memories() MemoryRepo
	Knowledge() KnowledgeRepo
	Outbox() OutboxRepo
	Artifacts() ArtifactRepo
	Ping(ctx context.Context) error
	Close() error
}

type SearchDocument struct {
	ID         string
	EntityType string            // "message" | "memory" | "knowledge_chunk"
	Scope      string            // e.g. "room:<id>", "global"
	OwnerID    string
	ObservedBy []string
	Text       string
	OccurredAt int64             // UTC Unix ms (시간 감쇄용)
	Revision   int64
	Vector     []float32         // nil이면 BM25만 색인
}

type SearchQuery struct {
	Text          string
	Vector        []float32        // nil이면 lexical-only
	Mode          string           // "hybrid" | "lexical" | "semantic"
	EntityTypes   []string
	Scopes        []string
	ObserverID    string           // 비어있지 않으면 observedBy에 해당 ID 포함 문서만 반환
	Limit         int
	KeywordWeight float64          // 기본 0.5
	HalfLifeTurns int              // 시간 감쇄 기준
	MinDecay      float64          // 기본 0.2
}

type SearchHit struct {
	ID         string
	EntityType string
	Score      float64
	Revision   int64
}

type SearchIndex interface {
	Upsert(ctx context.Context, doc SearchDocument) error
	UpsertBatch(ctx context.Context, docs []SearchDocument) error
	Delete(ctx context.Context, entityType, id string) error
	Search(ctx context.Context, q SearchQuery) ([]SearchHit, error)
	ConfigureVector(ctx context.Context, model string, dim int) error
	ResetAndRebuild(ctx context.Context, docs <-chan SearchDocument) error
	Counts(ctx context.Context) (docs uint64, vectors int, err error)
	Close() error
}

type BlobStore interface {
	Put(ctx context.Context, key string, r io.Reader, mediaType string) (size int64, sha256Hex string, err error)
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
	Close() error
}
```

### 4.3 `SearchIndex` 필수 불변식
1. `SearchQuery.ObserverID != ""`가 주어지면 `Bleve + HNSW`와 `OpenSearch` 모두 **후보 검색 단계(pre-filter) 또는 정확 필터링**에서 `ObservedBy`에 `ObserverID`가 포함된 문서만 반환해야 한다.
2. `Mode == "hybrid"`이고 `Vector == nil`이거나 벡터 인덱스가 아직 준비되지 않았으면 어휘(BM25) 결과로 폴백한다. 반면 `Mode == "semantic"`일 때 벡터가 없으면 `ErrUnavailable`을 반환한다.
3. `ResetAndRebuild`는 `Bleve + HNSW`의 경우 새 세대 디렉터리를 완성한 뒤 `current.json`을 원자적으로 교체하고, `OpenSearch`의 경우 새 backing index에 적재한 뒤 alias를 전환한다.
