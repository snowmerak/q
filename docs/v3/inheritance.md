# Q3 계승 현황과 실사용 검증 계획

[Q1 main](https://github.com/snowmerak/q/tree/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b) · [Q2 v2](https://github.com/snowmerak/q/tree/85048a8f267a5b6044f28116eb425b01867bdb49) · [Q3 v3](https://github.com/snowmerak/q/tree/6f039dab639500d04851acd0578e89a17611ad52) · [청사진의 계승 원칙](./blueprint.md#2-계승-범위)

**비교 기준은 Q3 `6f039da`다.** 아래 표와 ACP 설명은 그 시점의 기록이다. 이후 구현한 기능과 사용 방법은 [사용량과 복구](./preview.md#사용량과-복구), [ACP 연결](./preview.md#acp-연결), [프로젝트 지침과 스킬](./preview.md#프로젝트-지침과-스킬), [설치와 배포](./preview.md#설치와-배포)를 참고한다.

현재는 사용량과 문맥, 양방향 ACP 텍스트 대화, 프로젝트 지침과 스킬 탐색, 수동 압축과 복구, 패키지와 아이콘, Loom 조회와 자동·수동 GC를 지원한다. Git 변경 검토 화면과 에이전트별 도구 허용 목록은 남아 있다. 아래 장기 검증 시나리오는 별도로 진행한다.

## 두 버전에 있었고 Q3에서 더 필요한 것

| 기능과 이전 근거 | Q3에서 가능한 범위 | 완료를 확인할 사례 |
| --- | --- | --- |
| 사용량과 문맥 표시 · [Q1 집계](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/usagelog/analytics.go), [Q2 호출 기록](https://github.com/snowmerak/q/blob/85048a8f267a5b6044f28116eb425b01867bdb49/pkg/runtime/usage.go) | [회고](../../internal/q3/learn.go)는 호출 수와 입출력 토큰을 남긴다. [일반 응답](../../internal/q3/stream.go)과 압축, Decisions, 임베딩을 아우르는 사용량 기록과 조회 화면은 없다. | 한 작업의 각 호출을 에이전트·세션·모델·용도별로 추적한다. 취소·실패·재시도와 공급자가 보고하지 않은 수치를 구분한다. |
| Git 변경 검토 · [Q1](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/changes/git.go), [Q2](https://github.com/snowmerak/q/blob/85048a8f267a5b6044f28116eb425b01867bdb49/pkg/app/http_git.go) | [프로젝트 도구](../../internal/q3/loop.go)로 승인 후 Git 명령을 실행할 수 있다. 변경 파일 목록과 패치를 직접 살피는 화면은 없다. | 기존 변경이 있는 저장소에서 수정·추가·삭제와 스테이징 여부를 확인한다. 저장소 전체 변경과 이번 작업의 결과를 혼동하지 않는다. |
| 스킬 탐색과 부속 파일 · [Q1](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/agentskills/paths.go), [Q2](https://github.com/snowmerak/q/blob/85048a8f267a5b6044f28116eb425b01867bdb49/pkg/task/archive_skills.go) | [파일 등록](../../web/q3/panels.tsx), [자동 추천](../../internal/q3/hints.go), [구간 ID 조회](../../internal/q3/loop.go)가 있다. 사용자·저장소·프로젝트의 스킬 폴더 자동 탐색, 변경 감지, 상대 경로 자료 읽기는 빠졌다. | 같은 이름의 스킬을 두 범위에 두고 프로젝트 우선순위와 변경 후 재색인을 확인한다. 긴 `SKILL.md`의 뒷부분과 참조 문서까지 읽고 경로 이탈을 차단한다. |
| 수동 압축과 문맥 확인 · [Q1](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/app/compaction_request.go), [Q2](https://github.com/snowmerak/q/blob/85048a8f267a5b6044f28116eb425b01867bdb49/pkg/app/http.go) | [자동 압축](../../internal/q3/context.go)은 약 85%에서 작동하고 원문과 요약을 따로 보존한다. 화면은 요약 여부를 표시한다. 수동 압축과 현재 잔여량 표시는 없다. | 한도에 도달하기 전 직접 압축하고 다시 열어도 최신 지시, 실행 중인 목표, 미결 질문과 원문이 유지된다. |
| 도구 접근 범위 · [Q1 도구 범위](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/README.md), [Q2 호출 시 재검사](https://github.com/snowmerak/q/blob/85048a8f267a5b6044f28116eb425b01867bdb49/pkg/runtime/tools_loop.go) | [Q3](../../internal/q3/loop.go)는 프로젝트 유무와 위험 등급으로 도구를 제한하고 MCP 호출마다 승인받는다. 에이전트별 허용 목록이나 서버별 배정은 없다. | 한 에이전트에만 허용한 도구가 다른 에이전트의 목록에 없고, 이름을 직접 지정해 호출해도 거절된다. |
| 실패 후 이어가기 · [Q1](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/app/chat_recovery.go), [Q2](https://github.com/snowmerak/q/blob/85048a8f267a5b6044f28116eb425b01867bdb49/pkg/app/http.go) | [작업 경계와 재개](../../internal/q3/loop.go)가 있다. 응답이 잘리면 멈추고 실행 결과가 불확실한 도구는 확인 후 취소해야 한다. | 응답 잘림, 승인 중 재시작, 외부 작업 직후 연결 끊김을 나눠 복구한다. 이미 실행한 파일 변경과 외부 도구 호출을 반복하지 않는다. |
| Loom 운영 · [Q1](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/loom/store.go), [Q2](https://github.com/snowmerak/q/blob/85048a8f267a5b6044f28116eb425b01867bdb49/pkg/app/http_media.go) | [보관·조회·평가](../../pkg/task/loom.go), [자동·수동 GC](../../pkg/task/loom_gc.go), [용량과 GC 설정](../../web/q3/settings.tsx)을 지원한다. | [Loom 탭](../../web/q3/usage.tsx)에서 현재 범위의 원문과 예상 회수량을 확인하고 미참조 자료를 정리한다. |
| 설치와 배포 · [Q1](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/README.md), [Q2](https://github.com/snowmerak/q/blob/85048a8f267a5b6044f28116eb425b01867bdb49/.github/workflows/release.yml) | [CLI·데스크톱 빌드](../../Taskfile.yml)와 [CI](../../.github/workflows/ci.yml)가 있다. Q3 전용 설치 패키지와 릴리스 자동화는 없다. | 새 사용자 환경에서 설치·실행·업데이트하고 기존 `.q3` 데이터가 유지되는지 확인한다. |

## ACP는 어느 방향까지 연결됐나

| 방향 | 현재 확인한 경계 | 남은 작업 |
| --- | --- | --- |
| Q3 → 외부 ACP 에이전트 | [Q1 세션](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/app/session_acp.go)과 [Q2 요청 조립](https://github.com/snowmerak/q/blob/85048a8f267a5b6044f28116eb425b01867bdb49/pkg/runtime/engine.go)을 비교했다. Q3의 [게이트웨이](../../pkg/llm/gateway/gateway.go)와 [ACP 클라이언트](../../pkg/llm/providers/acp/provider.go)에 프로세스 실행, 모델 조회, 스트리밍, 취소, 세션 재사용 코드가 있다. | GUI에서 실행 명령·인자·작업 폴더를 등록하고 연결을 시험한다. 세션과 프로젝트를 전환한 뒤 외부 대화와 승인 요청이 섞이지 않아야 한다. |
| 외부 편집기 → Q3 | [Q1의 `q acp`](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/cmd/q/acp.go)는 표준 입출력 서버다. [Q3 CLI](../../cmd/q3/main.go)에는 이 진입점이 없다. | 편집기에서 Q3를 호출할 필요가 있을 때 별도 구현한다. 에이전트·프로젝트 선택, 새 대화·재개, 질문·승인, 취소를 1:1 세션에 연결한다. |
| 외부 MCP 클라이언트 → Q3 | [Q1 `q-mcp`](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/cmd/q-mcp/main.go)는 작업 도구를 제공했다. Q3의 [MCP 연결 관리](../../internal/q3ui/mcp.go)는 외부 서버의 도구를 가져오는 방향이다. | 외부에서 Q3 도구를 쓰려는 경우에만 검토한다. 현재 MCP 클라이언트 기능은 그대로 사용할 수 있다. |

**GUI에서 새 ACP 공급자를 저장할 수 없는 이유**는 [선택 목록](../../web/q3/settings.tsx)에 `acp`가 있지만 [설정 폼](../../internal/q3ui/settings.go)이 [필수값](../../pkg/llm/gateway/config.go)인 `acp.command`를 받지 않기 때문이다. 파일에 이미 등록한 공급자의 세부 설정은 기존 객체에서 유지한다.

[대화 요청](../../internal/q3/context.go)은 Q2가 전달하던 `ConversationID`, `WorkingDirectory`, `ACPMode`, `ACPPermissionPolicy`를 채우지 않는다. ACP 공급자는 텍스트를 전송하며 `ToolCalling=false`를 보고한다. 외부 에이전트의 자체 도구 활동을 Q3의 `task_start`·`task_complete` 또는 승인으로 간주할 수 없다. 먼저 외부 대화와 Q3가 직접 실행하는 작업의 경계를 정하고, 실제 외부 프로세스로 거절·취소·재접속을 확인해야 한다.

## 한쪽 버전에서 다시 살펴볼 기능

### Q1에서 가져올 작업 흐름

- **프로젝트 지침** · [루트와 하위 폴더의 AGENTS.md](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/agentinstructions/instructions.go)를 적용하고 [`.qignore`](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/internal/qignore/ignore.go)로 탐색 대상을 제어했다. Q3는 명시적으로 등록한 자료와 파일 도구를 사용한다. 하위 지침을 처음 만나면 쓰기 전에 읽게 하는 동작을 우선 검토한다.
- **코드 탐색과 변경 검토** · [LSP](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/tools/builtin/lsp.go), [파일별 diff](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/studio/frontend/src/files/InlineDiff.svelte), [커밋 검토](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/studio/frontend/src/changes/CommitReview.svelte)가 있었다. Q3에는 파일 검색과 줄 해시 편집이 있다. 정의·참조·진단, 변경 선택과 커밋 검토를 한 사람이 직접 쓰는 흐름으로 가져올 수 있다.
- **세션별 설정** · [Q1 Studio](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/README.md)는 대화별 모델과 추론 강도를 유지했다. Q3는 에이전트별 대화·회고·Decisions 기본값을 저장하고 입력창의 임시 모델 선택은 창 단위로 적용한다. 재개 시 어떤 설정을 따를지 선택할 여지가 있다.

### Q2에서 가져올 대화와 운영 기능

- **관계와 경험** · [Q2 경험 평가](https://github.com/snowmerak/q/blob/85048a8f267a5b6044f28116eb425b01867bdb49/pkg/memory/experience.go)는 감정·활성도와 신뢰 변화도 다뤘다. Q3는 [성격·관계·가치관](../../internal/q3/character.go)을 근거와 함께 저장한다. [회고](../../internal/q3/learn.go)는 사용자 원문을 요구하고 [자동 회상](../../internal/q3/recall.go)은 과거의 사용자 발언만 가져온다. 검증된 테스트 결과나 실패 기록을 회상하는 기능은 별도 후보로 둔다. 에이전트 자신의 답변만으로 가치를 강화하지 않는 규칙은 유지한다.
- **지식 관리** · [Q2](https://github.com/snowmerak/q/blob/85048a8f267a5b6044f28116eb425b01867bdb49/pkg/app/http.go)는 문서 목록·수정·삭제·검색 API를 제공했다. Q3는 텍스트 등록, 검색, `q3 sync -agent ALIAS -all` 재색인이 가능하다. 원문과 현재 색인 버전, 실패한 문서, 재시도 상태를 화면에서 확인할 수 있으면 장기 운영에 유용하다.
- **입력과 접근성** · [음성 전사](https://github.com/snowmerak/q/blob/85048a8f267a5b6044f28116eb425b01867bdb49/pkg/app/http_asr.go), [미디어 업로드](https://github.com/snowmerak/q/blob/85048a8f267a5b6044f28116eb425b01867bdb49/pkg/app/http_media.go), [모바일 대화·승인](https://github.com/snowmerak/q/blob/85048a8f267a5b6044f28116eb425b01867bdb49/pkg/app/mobile_web.go), [트레이 상주](https://github.com/snowmerak/q/blob/85048a8f267a5b6044f28116eb425b01867bdb49/README.md)는 선택 기능이다. Q3의 외부 모델 게이트웨이를 모바일 대화 화면으로 사용할 수는 없다.
- **대규모 프로젝트 검색** · Q2에서 가져온 [파일 검색 인덱스](../../pkg/task/file_search_index.go)는 허용 루트가 있으면 사용하지 않는다. [Q3 프로젝트](../../internal/q3/loop.go)는 항상 루트를 전달하므로 직접 검색 경로를 쓴다. 속도 문제가 관측되면 프로젝트 격리를 유지하는 방식으로 최적화한다.

**명시적으로 보류한 범위**는 그룹 대화, 서브에이전트·위임, 이슈·티켓이다. 작업 세션 선택과 페르소나 사전 작성 절차도 되살릴 필요가 없다. Q2 데이터 자동 이관과 기억 자동 삭제는 제외한다. [Q1 최종판](https://github.com/snowmerak/q/blob/8ca975e6d0a01496ceaa21a53abaf6e3baa8437b/README.md)에서 제거된 `learn`은 [이전 학습 구현](https://github.com/snowmerak/q/blob/82ac75405ba920ec3d04625c22fc0c67ae87c48f/thinker/runner.go)을 기준으로 삼는다.

## 장기 실사용에서 기록할 것

[현재 저장 방식](../../internal/q3/state.go)은 전체 상태를 `agents.json` 한 파일에 원자적으로 교체한다. [화면 조회](../../internal/q3ui/view.go)도 세션 이력을 순회한다. 기록이 커질 때의 지연은 아직 측정하지 않았다. 먼저 같은 환경에서 누적 턴 수와 파일 크기에 따른 변화를 기록한다.

| 시나리오 | 남길 증거와 통과 기준 |
| --- | --- |
| 같은 에이전트로 여러 날 대화 | 호칭과 말투를 정정한 뒤 새 세션·모델 변경·재시작을 거쳐도 최신 정정을 따른다. 잘못된 회상은 인용 원문과 함께 기록한다. |
| 같은 사건 반복과 독립된 반례 | 재진술·자기 답변은 추가 근거가 되지 않는다. 서로 다른 사용자 경험으로만 가치관이 바뀌며 반례가 생기면 적용 조건의 변화를 추적할 수 있다. |
| 두 에이전트와 두 프로젝트 | 각 범위에 고유 문구를 넣는다. 자동 회상, 지식·스킬 검색, 원문 ID, Loom 참조 중 허용 범위 밖의 결과는 한 건도 없어야 한다. |
| 회고 도중 사용자 입력·종료 | 새 요청이 우선한다. 재시작 후 같은 구간을 중복 반영하지 않는다. 회고별 호출·토큰·실패·부분 완료를 기록한다. |
| 검색·모델 장애와 재색인 | 검색 중단 중에도 원문이 남는다. 복구 후 같은 문서를 재색인해도 중복·구버전 노출이 없다. 추천이 부적절하거나 누락된 질문과 후보를 기록한다. |
| 긴 작업과 저장소 증가 | 압축 전후 목표, 승인 상태, 도구 실행 횟수를 대조한다. 시작·대화 열기·저장·첫 응답 지연, `agents.json` 크기, Loom 사용량 추이를 비교한다. |

**확인 범위** · 세 Git 스냅샷의 코드와 화면을 대조하고 아래 패키지 테스트를 실행해 모두 통과했다. ACP 테스트는 테스트용 프로세스를 사용한다. 실제 외부 ACP 에이전트와의 연동, 장기간의 모델 품질·비용·성능은 이번 확인 범위에 포함되지 않는다.

```sh
go test -count=1 ./pkg/llm/providers/acp ./pkg/llm/gateway ./cmd/q3 ./internal/q3/... ./internal/q3ui ./pkg/task
```
