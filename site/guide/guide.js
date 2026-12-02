(() => {
  const htmlLangMap = {
    ko: "ko",
    en: "en",
    ja: "ja",
    "zh-cn": "zh-CN",
  };

  const pageTitles = {
    ko: "Q v2 사용자 매뉴얼 & ACP 연동 가이드",
    en: "Q v2 User Manual & ACP Integration Guide",
    ja: "Q v2 ユーザーマニュアル & ACP 連携ガイド",
    "zh-cn": "Q v2 用户手册与 ACP 集成指南",
  };

  const dict = {
    ko: {
      "nav.aria": "주요 탐색",
      "nav.home": "홈",
      "nav.architecture": "아키텍처",
      "nav.guide": "가이드",
      "nav.download": "다운로드",
      "nav.specs": "설계 문서",
      "controls.langAria": "언어 선택",
      "controls.themeAria": "테마 전환",
      "controls.copy": "복사",
      "controls.copied": "복사됨",
      "toc.aria": "가이드 목차",
      "toc.title": "매뉴얼 목차",
      "toc.mobileSummary": "목차 보기",
      "toc.quickstart": "1. 설치 및 빠른 시작",
      "toc.providers": "2. 프로바이더 & 역할 구성",
      "toc.acp": "3. ACP 에이전트 연동",
      "toc.characters": "4. 캐릭터·페르소나 설정",
      "toc.rooms": "5. 룸 운영·기억·컴팩션",
      "toc.tools": "6. 도구·승인·Skills·임베딩",
      "toc.mobileStorage": "7. 데스크톱·모바일·스토리지",
      "toc.troubleshooting": "8. 문제 해결",
      "hero.badge": "Q v2 공식 사용자 매뉴얼",
      "hero.title": "Q Studio 사용 및 ACP 에이전트 연동 가이드",
      "hero.lead":
        "설치부터 HTTP·ACP 프로바이더 연결, 캐릭터별 모델·추론 강도·ACP 모드 지정, 승인 게이트 도구 및 모바일 웹 호스팅까지 Q v2의 핵심 워크플로우를 정리합니다.",
      "s1.title": "1. 설치 및 빠른 시작",
      "s1.p1": "운영체제에 맞는 데스크톱 앱을 받아 실행하거나, CLI 서버를 시작하고 브라우저에서 Q를 여세요. 새 데이터 디렉터리에는 편집할 수 있는 User 페르소나와 Quincy 캐릭터가 만들어집니다.",
      "s1.l1Label": "모델 제공자 연결",
      "s1.l1Text": "Settings → Providers에서 사용할 제공자를 추가하고 활성화합니다. API 방식이면 키를 준비하고, 로컬 CLI나 ACP를 쓰면 해당 에이전트를 먼저 설치하고 인증합니다.",
      "s1.l2Label": "기본 대화 모델 선택",
      "s1.l2Text": "Settings → Models & Roles에서 Default Chat Model을 선택합니다.",
      "s1.l3Label": "첫 대화 시작",
      "s1.l3Text": "Rooms에서 New를 눌러 Direct 방을 만듭니다. 페르소나와 캐릭터를 선택한 뒤 메시지를 보내세요. 새로 설치했다면 User와 Quincy로 시작할 수 있습니다.",
      "s1.codeTitle": "첫 대화 설정",
      "s1.downloadLink": "설치 파일과 CLI 실행 방법 보기",
      "s2.title": "2. 프로바이더 & 역할(Roles) 구성",
      "s2.p1":
        "좌측 내비게이션에서 Settings → Providers 탭을 열면 프리셋 버튼으로 업스트림 API, 로컬 CLI, ACP 에이전트를 등록하고 자동 저장(핫 리로드)할 수 있습니다.",
      "s2.thType": "유형",
      "s2.thExample": "지원 대상",
      "s2.thAuth": "인증 / 실행 방식",
      "s2.r1Ex": "OpenAI 호환 API, OpenRouter, Anthropic, Gemini, xAI Grok",
      "s2.r1Auth":
        "config.json에 키를 직접 쓰지 않고 api_key_env(예: OPENAI_API_KEY, GEMINI_API_KEY) 환경 변수 이름을 지정합니다.",
      "s2.r2Ex": "로컬 Codex CLI / ChatGPT OAuth 세션",
      "s2.r2Auth":
        "로컬 CLI 로그인 또는 OAuth 세션을 사용하며 별도 API 키 없이 동작합니다.",
      "s2.r3Ex": "AGY ACP, Codex ACP, Grok ACP, 커스텀 ACP v1 에이전트",
      "s2.r3Auth":
        "stdio JSON-RPC 서브프로세스로 연결하며 에이전트 자체 세션을 유지합니다.",
      "s2.p2":
        "저장 후 Models & Roles 탭에서 발견된 모델(prefix/model 형식)과 ACP 배지·지원 추론 강도를 확인하고, 전역 기본 역할(Chat, Memory, Recall Planner, Decisions)에 모델을 배정합니다.",
      "s3.title": "3. ACP(Agent Client Protocol) v1 에이전트 연동",
      "s3.p1": "ACP는 Agent Client Protocol의 약자입니다. Q는 설치된 에이전트를 로컬 프로세스로 실행해 표준 입출력으로 연결합니다. 지원하는 모델과 모드는 에이전트가 알려주는 목록에서 확인할 수 있습니다.",
      "s3.hPresets": "지원 프리셋 한눈에 보기",
      "s3.thPreset": "프리셋",
      "s3.thCmd": "기본 Command & Args",
      "s3.thNotes": "사전 조건 및 특징",
      "s3.rAgy": "Antigravity CLI를 설치하고 인증한 뒤 사용합니다. 모델과 모드 목록은 CLI가 제공하는 항목에 따라 달라집니다.",
      "s3.rCodex": "이 프리셋은 npx로 Codex ACP 어댑터를 시작합니다. Node.js와 npx가 필요하며, 첫 실행에는 패키지 다운로드 시간이 걸릴 수 있습니다. 초기화 제한 시간의 기본 예시는 60초입니다.",
      "s3.rGrok":
        "터미널에서 미리 grok 로그인(인증 세션 생성)이 완료되어 있어야 session/new가 성공합니다.",
      "s3.rCustomCmd": "사용자 지정 커맨드",
      "s3.rCustom":
        "ACP v1 stdio JSON-RPC를 지원하는 임의의 바이너리, 인자, 환경 변수(KEY=VALUE), 작업 디렉터리를 지정합니다.",
      "s3.hPerm": "권한 정책(Permission Policy) 및 실행 구조",
      "s3.permInherit": "Q의 승인 정책을 상속합니다. bypass는 에이전트의 권한 요청을 허용하고, auto-detection은 read, search, fetch, think 종류만 자동 허용합니다. request는 ACP 권한 요청을 거부합니다.",
      "s3.permForce":
        "프로바이더 단위로 에이전트의 권한 요청을 일괄 허용하거나 일괄 거부합니다.",
      "s3.calloutTitle": "ACP 에이전트의 도구 실행",
      "s3.calloutBody": "ACP 에이전트는 자체 도구를 실행하고 결과를 Q 타임라인에 활동으로 보냅니다. 에이전트 권한 요청은 위 정책으로 처리되며, Q의 내장 도구 승인 카드와는 별도로 동작합니다.",
      "s3.codeTitle": "llm.providers에 추가하는 ACP 제공자 예시",
      "s4.title": "4. 캐릭터 & 페르소나 설정",
      "s4.p1":
        "Characters 화면에서는 사용자 페르소나(User Personas)와 AI 캐릭터를 관리하고, 캐릭터별로 대화 모델과 ACP 옵션을 직접 연결할 수 있습니다.",
      "s4.step1Label": "Chat Provider Filter 선택",
      "s4.step1Text":
        "활성 프로바이더 목록에서 All providers 또는 특정 프로바이더(ACP 프로바이더는 [ACP]로 표시)를 선택하면 아래 Chat Model 목록이 해당 prefix로 즉시 필터링됩니다.",
      "s4.step2Label": "Chat Model Override 선택",
      "s4.step2Text":
        "프로바이더를 바꾸면 기존 모델이 없을 때 해당 프로바이더의 첫 번째 발견 모델로 전환되거나, 커스텀 입력을 유지할 수 있습니다.",
      "s4.step3Label": "Chat Reasoning Effort 선택",
      "s4.step3Text":
        "선택된 모델(또는 전역 기본 모델)이 지원하는 추론 강도(예: low, medium, high, xhigh, max, ultra)만 표시되며 지원하지 않는 경우 비활성화됩니다.",
      "s4.step4Label": "ACP Mode 선택 (조건부 표시)",
      "s4.step4Text":
        "ACP 모델 또는 [ACP] 프로바이더가 활성화된 경우에만 ACP Mode 드롭다운이 나타납니다. 발견된 모드 중 선택하거나 프로바이더 기본값을 상속(Inherit provider default)할 수 있습니다.",
      "s4.p2":
        "그 외 캐릭터 장기/중기 목표(Initial Goals), 아바타, 페르소나별 첫인상(First Impression)과 페르소나 설정도 같은 화면에서 편집합니다.",
      "s5.title": "5. 룸 운영 · 기억 · 컴팩션",
      "s5.p1":
        "Rooms에서 1:1 Direct 룸 또는 멀티캐릭터 Group 룸을 생성해 대화와 작업을 진행합니다.",
      "s5.l1Label": "Room Settings 오버라이드",
      "s5.l1Text":
        "각 룸의 Room Settings에서 Chat Provider Filter, Chat Model Override, Chat Reasoning Effort, ACP Mode Override를 룸 단위로 덮어쓸 수 있습니다. 1:1 룸에서는 캐릭터의 ACP Mode를 그대로 상속(Inherit character mode)하도록 둘 수 있습니다.",
      "s5.l2Label": "실시간 개입(Intercept) & 세션 재사용",
      "s5.l2Text":
        "응답 스트리밍 중 중지하거나 새 메시지를 끼워 넣을 수 있으며, ACP 백엔드는 대화 프리픽스가 유지되는 동안 동일 세션을 재사용해 문맥을 빠르게 이어갑니다(취소 시 session/cancel 전송).",
      "s5.l3Label": "Show State & 수동 Compact",
      "s5.l3Text":
        "우측 상단 Show State 패널에서 캐릭터 공유 가치관(Values), 룸별 감정(Self Affect)·신뢰도, 목표를 확인할 수 있으며 Compact 버튼으로 컨텍스트를 수동 압축해 토큰 사용량을 관리할 수 있습니다.",
      "s6.title": "6. 도구 · 승인 게이트 · Skills · 임베딩",
      "s6.l1Label": "승인 정책(Approval Policy)",
      "s6.l1Text":
        "룸 또는 캐릭터 단위로 bypass(모두 허용), auto-detection(위험 동작만 승인 요청), request(항상 사용자 승인 요청) 중 하나를 지정합니다.",
      "s6.l2Label": "내장 도구 & 작업 디렉터리",
      "s6.l2Text":
        "파일 편집, 셸 명령, 지식 아카이브, Loom 아티팩트, CDP 브라우저 자동화, MCP 도구를 지원하며 룸 설정에서 Working Directory 탐색 팝업으로 작업 폴더를 지정할 수 있습니다.",
      "s6.l3Label": "Knowledge & Skills",
      "s6.l3Text":
        "전역/워크스페이스 SKILL.md와 리소스 경로를 색인해 필요한 시점에 스킬 컨텍스트를 불러옵니다.",
      "s6.l4Label": "Embeddings 탭",
      "s6.l4Text":
        "등록된 OpenAI 호환 프로바이더(provider_id)를 재사용하거나 별도 /embeddings 엔드포인트를 연결해 Bleve+HNSW 하이브리드 회상을 활성화합니다.",
      "s7.title": "7. 데스크톱 트레이 · 모바일 웹 · 스토리지",
      "s7.p1":
        "Settings → Storage & Server 탭에서 데이터베이스·검색·블롭 스토리지 백엔드와 모바일 웹 리스너를 구성합니다.",
      "s7.l1Label": "조합 가능한 백엔드",
      "s7.l1Text":
        "RDB(SQLite, PostgreSQL, MySQL), 검색(Bleve+HNSW, OpenSearch), Blob(Local, S3)을 조합해 저장할 수 있습니다.",
      "s7.l2Label": "모바일 전용 웹 호스팅(mobile_web)",
      "s7.l2Text": "Settings → Storage & Server에서 Mobile Web Server를 켜면 Rooms에 접속할 수 있습니다. 기본 포트는 17071이며 접속 주소는 Reachable Mobile Web URLs에 표시됩니다. 룸과 승인 기능에 로그인 없이 접근할 수 있으니 신뢰하는 LAN이나 VPN에서만 사용하세요.",
      "s7.l3Label": "로그인 자동 실행(start_at_login)",
      "s7.l3Text": "데스크톱 앱은 로그인 시 트레이에서 실행되도록 설정할 수 있습니다. 기본 자동 설정은 모바일 웹 활성화 여부를 따릅니다.",
      "s8.title": "8. 문제 해결 (Troubleshooting)",
      "s8.l1Label": "Codex ACP 첫 실행 타임아웃",
      "s8.l1Text":
        "npx 최초 실행 시 패키지 다운로드로 시간이 길어질 수 있습니다. Init Timeout을 60s 이상으로 두거나 터미널에서 npm i -g @agentclientprotocol/codex-acp를 한 번 실행해 두세요.",
      "s8.l2Label": "Grok ACP 인증 오류 (-32000 Authentication required)",
      "s8.l2Text":
        "grok CLI가 로그인되지 않았을 때 발생합니다. 터미널에서 grok을 실행해 인증을 마친 뒤 Settings에서 프로바이더를 다시 저장하세요.",
      "s8.l3Label": "상태 및 발견 모델 직접 점검",
      "s8.l3Text":
        "로컬 서버가 정상인지 확인할 때는 GET /api/v1/health(status: ready)와 GET /api/v1/models(providers 및 models 배열) 응답을 조회하면 됩니다.",
      "s8.codeTitle": "로컬 헬스 & 프로바이더 디스커버리 점검",
      "footer.note": "Q v2 — 로컬 우선 캐릭터 대화 & 자율 도구 스튜디오",
      "footer.releases": "Releases",
    },
    en: {
      "nav.aria": "Primary navigation",
      "nav.home": "Home",
      "nav.architecture": "Architecture",
      "nav.guide": "Guide",
      "nav.download": "Download",
      "nav.specs": "Specs",
      "controls.langAria": "Select language",
      "controls.themeAria": "Switch theme",
      "controls.copy": "Copy",
      "controls.copied": "Copied",
      "toc.aria": "Guide table of contents",
      "toc.title": "Manual Contents",
      "toc.mobileSummary": "Table of contents",
      "toc.quickstart": "1. Installation & Quick Start",
      "toc.providers": "2. Providers & Role Mapping",
      "toc.acp": "3. ACP Agent Integration",
      "toc.characters": "4. Characters & Personas",
      "toc.rooms": "5. Rooms, Memory & Compaction",
      "toc.tools": "6. Tools, Approval, Skills & Embeddings",
      "toc.mobileStorage": "7. Desktop Tray, Mobile Web & Storage",
      "toc.troubleshooting": "8. Troubleshooting",
      "hero.badge": "Q v2 Official User Manual",
      "hero.title": "Q Studio User Manual & ACP Integration Guide",
      "hero.lead":
        "Walk through installation, HTTP & ACP provider setup, per-character model/reasoning/ACP mode bindings, approval-gated tools, and built-in mobile web hosting.",
      "s1.title": "1. Installation & Quick Start",
      "s1.p1": "Start the desktop app, or start the CLI server and open Q in a browser. A fresh data directory comes with an editable User persona and a character named Quincy.",
      "s1.l1Label": "Connect a provider",
      "s1.l1Text": "In Settings → Providers, add and enable a provider. Have the API key ready if required. For a local CLI or ACP provider, install and authenticate the agent first.",
      "s1.l2Label": "Choose a chat model",
      "s1.l2Text": "In Settings → Models & Roles, choose a Default Chat Model.",
      "s1.l3Label": "Start your first chat",
      "s1.l3Text": "In Rooms, select New and create a Direct room. Pick a persona and a character, then send a message. On a fresh installation, start with User and Quincy.",
      "s1.codeTitle": "Set up your first chat",
      "s1.downloadLink": "Find downloads and CLI commands",
      "s2.title": "2. Providers & Role Mapping",
      "s2.p1":
        "Open Settings → Providers in the left rail to add upstream HTTP APIs, local CLIs, or ACP agents using quick presets with live autosave and hot-reload.",
      "s2.thType": "Type",
      "s2.thExample": "Supported Backends",
      "s2.thAuth": "Auth / Execution",
      "s2.r1Ex": "OpenAI-compatible APIs, OpenRouter, Anthropic, Gemini, xAI Grok",
      "s2.r1Auth":
        "Reference api_key_env variable names (e.g. OPENAI_API_KEY, GEMINI_API_KEY) so secrets never live inside config.json.",
      "s2.r2Ex": "Local Codex CLI / ChatGPT OAuth session",
      "s2.r2Auth":
        "Uses existing local CLI credentials or OAuth tokens with no separate API key field.",
      "s2.r3Ex": "AGY ACP, Codex ACP, Grok ACP, and custom ACP v1 stdio agents",
      "s2.r3Auth":
        "Spawns the agent as a stdio JSON-RPC subprocess and reuses multi-turn agent sessions.",
      "s2.p2":
        "After saving, inspect Models & Roles for discovered prefix/model IDs, ACP badges, and supported reasoning efforts, then assign global defaults for Chat, Memory, Recall Planner, and Decisions.",
      "s3.title": "3. ACP (Agent Client Protocol) v1 Integration",
      "s3.p1": "ACP stands for Agent Client Protocol. Q starts the installed agent as a local process and connects over standard input and output. Available models and modes depend on what the agent reports.",
      "s3.hPresets": "Built-in ACP Presets",
      "s3.thPreset": "Preset",
      "s3.thCmd": "Default Command & Args",
      "s3.thNotes": "Prerequisites & Behavior",
      "s3.rAgy": "Install and authenticate the Antigravity CLI first. Model and mode lists depend on what your CLI reports.",
      "s3.rCodex": "This preset starts the Codex ACP adapter through npx. It requires Node.js and npx. The first run may download the package, and the preset allows 60 seconds for initialization.",
      "s3.rGrok":
        "Requires an active grok CLI login session in your terminal before session/new can succeed.",
      "s3.rCustomCmd": "Custom binary & args",
      "s3.rCustom":
        "Configure any stdio ACP v1 binary, comma-separated args, KEY=VALUE environment variables, working directory, fallback model, and timeout.",
      "s3.hPerm": "Permission Policy & Tool Execution Boundary",
      "s3.permInherit": "Follows Q’s effective approval policy. Bypass permits agent permission requests. Auto-detection permits only read, search, fetch, and think requests. Request mode rejects ACP permission requests.",
      "s3.permForce":
        "Unconditionally allow or reject agent tool permission requests for that provider.",
      "s3.calloutTitle": "How ACP agents run tools",
      "s3.calloutBody": "ACP agents run their own tools and report activity to Q’s timeline. The policy above handles permission requests from the agent. Q’s built-in tool approval cards apply to Q’s own tools.",
      "s3.codeTitle": "Example ACP entry for llm.providers",
      "s4.title": "4. Characters & Personas",
      "s4.p1":
        "Use the Characters view to manage User Personas and AI characters, including per-character provider filters, models, reasoning efforts, and ACP modes.",
      "s4.step1Label": "Chat Provider Filter",
      "s4.step1Text":
        "Pick All providers or a configured provider (ACP entries are tagged [ACP]) to filter Chat Model Override by prefix.",
      "s4.step2Label": "Chat Model Override",
      "s4.step2Text":
        "Switching providers keeps a matching override, falls back to the provider's first discovered model, or lets you enter a custom model ID.",
      "s4.step3Label": "Chat Reasoning Effort",
      "s4.step3Text":
        "Adapts to the effective model's supported efforts (such as low, medium, high, xhigh, max, ultra) and disables cleanly when unsupported.",
      "s4.step4Label": "ACP Mode (conditional)",
      "s4.step4Text":
        "Shown whenever an ACP model or [ACP] provider is active. Inherit the provider default or pin a discovered mode per character.",
      "s4.p2":
        "Initial Goals (long/medium), character avatars, and per-character Persona First Impression & Settings are also edited here.",
      "s5.title": "5. Rooms, Memory & Compaction",
      "s5.p1":
        "Create Direct (1:1) or Group multi-character rooms under Rooms to chat and collaborate on real workspace tasks.",
      "s5.l1Label": "Room Settings Overrides",
      "s5.l1Text":
        "Override Chat Provider Filter, Chat Model Override, Chat Reasoning Effort, and ACP Mode Override per room. Direct rooms can inherit the character's ACP Mode automatically.",
      "s5.l2Label": "Mid-Turn Intercept & Session Reuse",
      "s5.l2Text":
        "Stop or cut in while responses stream; ACP reuses matching conversation prefixes via an LRU session cache and sends session/cancel on cancellation.",
      "s5.l3Label": "Show State & Manual Compact",
      "s5.l3Text":
        "Inspect character-scoped Values, room Self Affect & Trust, and active Goals via Show State, and trigger Compact manually to summarize older turns and control token usage.",
      "s6.title": "6. Tools, Approval Gate, Skills & Embeddings",
      "s6.l1Label": "Approval Policies",
      "s6.l1Text":
        "Set bypass (always allow), auto-detection (gate sensitive actions), or request (always confirm) per room or character.",
      "s6.l2Label": "Built-in Tools & Working Directory",
      "s6.l2Text":
        "Includes file tools, shell execution (with Working Directory picker), Knowledge Archive, Loom Artifacts, CDP browser automation, and MCP servers.",
      "s6.l3Label": "Knowledge & Skills",
      "s6.l3Text":
        "Indexes global and workspace SKILL.md files along with resource paths for on-demand skill loading.",
      "s6.l4Label": "Embeddings Tab",
      "s6.l4Text":
        "Reuse a configured OpenAI-compatible provider (provider_id) or external /embeddings URL for Bleve+HNSW hybrid recall.",
      "s7.title": "7. Desktop Tray, Mobile Web & Storage",
      "s7.p1":
        "Configure authoritative databases, search indexes, blob stores, and the mobile Rooms listener under Settings → Storage & Server.",
      "s7.l1Label": "Composable Backends",
      "s7.l1Text":
        "Combine SQLite, PostgreSQL, or MySQL for authority with Bleve+HNSW or OpenSearch for search and Local or S3 storage for blobs.",
      "s7.l2Label": "Mobile Web Hosting (mobile_web)",
      "s7.l2Text": "Enable Mobile Web Server in Settings → Storage & Server to access Rooms. The default port is 17071. Use the address under Reachable Mobile Web URLs. Rooms and approvals are accessible without signing in, so use a trusted LAN or VPN.",
      "s7.l3Label": "Launch at Login (start_at_login)",
      "s7.l3Text": "The desktop app can start in the tray at sign-in. In Automatic mode, this follows whether mobile web is enabled.",
      "s8.title": "8. Troubleshooting",
      "s8.l1Label": "Codex ACP first-run timeout",
      "s8.l1Text":
        "Downloading via npx on the first run can exceed shorter timeouts. Keep Init Timeout at 60s+ or pre-install once with npm i -g @agentclientprotocol/codex-acp.",
      "s8.l2Label": "Grok ACP auth error (-32000 Authentication required)",
      "s8.l2Text":
        "Sign in with the grok CLI in your terminal first, then save the Grok ACP provider again in Settings to trigger model discovery.",
      "s8.l3Label": "Verify health & model catalog directly",
      "s8.l3Text":
        "Check GET /api/v1/health (status: ready) and GET /api/v1/models (providers and models arrays) against your local listener.",
      "s8.codeTitle": "Inspect local health & discovered providers",
      "footer.note": "Q v2 — Local-first character chat & autonomous tool studio",
      "footer.releases": "Releases",
    },
    ja: {
      "nav.aria": "メインナビゲーション",
      "nav.home": "ホーム",
      "nav.architecture": "アーキテクチャ",
      "nav.guide": "ガイド",
      "nav.download": "ダウンロード",
      "nav.specs": "設計ドキュメント",
      "controls.langAria": "言語を選択",
      "controls.themeAria": "テーマを切り替え",
      "controls.copy": "コピー",
      "controls.copied": "コピー済み",
      "toc.aria": "ガイド目次",
      "toc.title": "マニュアル目次",
      "toc.mobileSummary": "目次を開く",
      "toc.quickstart": "1. インストール & クイックスタート",
      "toc.providers": "2. プロバイダー & ロール設定",
      "toc.acp": "3. ACP エージェント連携",
      "toc.characters": "4. キャラクター・ペルソナ設定",
      "toc.rooms": "5. ルーム運用・記憶・圧縮",
      "toc.tools": "6. ツール・承認・Skills・Embedding",
      "toc.mobileStorage": "7. デスクトップ・モバイル・ストレージ",
      "toc.troubleshooting": "8. トラブルシューティング",
      "hero.badge": "Q v2 公式ユーザーマニュアル",
      "hero.title": "Q Studio 操作 & ACP エージェント連携ガイド",
      "hero.lead":
        "インストール、HTTP・ACP プロバイダー接続、キャラクター別のモデル・推論強度・ACP モード設定、承認ゲート付きツール、モバイル Web 配信までの手順をまとめています。",
      "s1.title": "1. インストール & クイックスタート",
      "s1.p1": "デスクトップアプリを起動するか、CLI サーバーを起動してブラウザーで Q を開きます。新しいデータディレクトリには、編集できる User ペルソナと Quincy キャラクターが用意されます。",
      "s1.l1Label": "プロバイダーを接続する",
      "s1.l1Text": "Settings → Providers で使用するプロバイダーを追加し、有効にします。必要なら API キーを用意します。ローカル CLI や ACP の場合は、先にエージェントをインストールし認証を済ませます。",
      "s1.l2Label": "既定のチャットモデルを選ぶ",
      "s1.l2Text": "Settings → Models & Roles で Default Chat Model を選択します。",
      "s1.l3Label": "最初の会話を始める",
      "s1.l3Text": "Rooms で New を選び、Direct ルームを作成します。ペルソナとキャラクターを選んでメッセージを送ります。初回は User と Quincy ですぐに始められます。",
      "s1.codeTitle": "最初の会話を設定する",
      "s1.downloadLink": "ダウンロードと CLI の起動方法を見る",
      "s2.title": "2. プロバイダー & ロール (Roles) 設定",
      "s2.p1":
        "左ナビゲーションの Settings → Providers からプリセットを使って HTTP API、ローカル CLI、ACP エージェントを追加し、自動保存・ホットリロードできます。",
      "s2.thType": "種別",
      "s2.thExample": "対応バックエンド",
      "s2.thAuth": "認証 / 実行方式",
      "s2.r1Ex": "OpenAI 互換 API、OpenRouter、Anthropic、Gemini、xAI Grok",
      "s2.r1Auth":
        "config.json に生キーを書かず api_key_env（OPENAI_API_KEY 等）に環境変数名を指定します。",
      "s2.r2Ex": "ローカル Codex CLI / ChatGPT OAuth セッション",
      "s2.r2Auth":
        "ローカル CLI のログイン状態や OAuth セッションをそのまま利用します。",
      "s2.r3Ex": "AGY ACP、Codex ACP、Grok ACP、カスタム ACP v1 エージェント",
      "s2.r3Auth":
        "stdio JSON-RPC サブプロセスとして起動し、エージェント側のセッションを維持します。",
      "s2.p2":
        "保存後は Models & Roles タブで取得された prefix/model ID と ACP バッジ・推論強度を確認し、Chat / Memory / Recall Planner / Decisions の既定ロールを割り当てます。",
      "s3.title": "3. ACP (Agent Client Protocol) v1 連携",
      "s3.p1": "ACP は Agent Client Protocol の略です。Q はインストール済みのエージェントをローカルプロセスとして起動し、標準入出力で接続します。利用できるモデルやモードはエージェントから取得します。",
      "s3.hPresets": "内蔵 ACP プリセット一覧",
      "s3.thPreset": "プリセット",
      "s3.thCmd": "既定 Command & Args",
      "s3.thNotes": "前提条件と特徴",
      "s3.rAgy": "先に Antigravity CLI をインストールし、認証を済ませます。モデルとモードの一覧は CLI が返す内容によって変わります。",
      "s3.rCodex": "このプリセットは npx で Codex ACP アダプターを起動します。Node.js と npx が必要です。初回はパッケージの取得に時間がかかる場合があり、プリセットの初期化タイムアウトは 60 秒です。",
      "s3.rGrok":
        "あらかじめターミナルで grok CLI にログイン済みである必要があります（未ログイン時は session/new が認証エラーになります）。",
      "s3.rCustomCmd": "任意のコマンド",
      "s3.rCustom":
        "ACP v1 stdio JSON-RPC 対応のバイナリ、引数、環境変数 (KEY=VALUE)、作業ディレクトリを指定できます。",
      "s3.hPerm": "権限ポリシー (Permission Policy) と実行境界",
      "s3.permInherit": "Q の承認ポリシーを引き継ぎます。bypass は権限リクエストを許可し、auto-detection は read、search、fetch、think のみ自動で許可します。request は ACP の権限リクエストを拒否します。",
      "s3.permForce":
        "プロバイダー単位でツール権限リクエストを常に許可または常に拒否します。",
      "s3.calloutTitle": "ACP エージェントのツール実行",
      "s3.calloutBody": "ACP エージェントは独自のツールを実行し、アクティビティを Q のタイムラインに送ります。エージェントの権限リクエストは上記のポリシーで処理し、Q の承認カードは組み込みツールに適用します。",
      "s3.codeTitle": "llm.providers に追加する ACP の設定例",
      "s4.title": "4. キャラクター & ペルソナ設定",
      "s4.p1":
        "Characters 画面ではユーザーペルソナと AI キャラクターを管理し、キャラクターごとにプロバイダー・モデル・推論強度・ACP モードを指定できます。",
      "s4.step1Label": "Chat Provider Filter",
      "s4.step1Text":
        "有効なプロバイダー一覧から All providers または個別プロバイダー（ACP は [ACP] 表示）を選ぶと、下の Chat Model 一覧が prefix で絞り込まれます。",
      "s4.step2Label": "Chat Model Override",
      "s4.step2Text":
        "プロバイダー切り替え時に既存モデルが一致しない場合は先頭の発見モデルへ切り替わり、カスタム入力も指定できます。",
      "s4.step3Label": "Chat Reasoning Effort",
      "s4.step3Text":
        "対象モデルがサポートする推論強度（low, medium, high, xhigh, max, ultra 等）のみ選択でき、非対応モデルでは無効化されます。",
      "s4.step4Label": "ACP Mode（条件付き表示）",
      "s4.step4Text":
        "ACP モデルまたは [ACP] プロバイダー選択時のみ表示され、プロバイダー既定値の継承または個別モード固定を選べます。",
      "s4.p2":
        "長期・中期の Initial Goals、アバター、ペルソナごとの First Impression や設定もここで管理します。",
      "s5.title": "5. ルーム運用・記憶・コンテキスト圧縮",
      "s5.p1":
        "Rooms では 1対1 の Direct ルームや複数キャラクターの Group ルームを作成して会話と作業を進めます。",
      "s5.l1Label": "Room Settings 上書き",
      "s5.l1Text":
        "Chat Provider Filter、Chat Model Override、Chat Reasoning Effort、ACP Mode Override をルーム単位で変更できます。Direct ルームではキャラクター側の ACP Mode を継承可能です。",
      "s5.l2Label": "リアルタイム割り込み & セッション再利用",
      "s5.l2Text":
        "ストリーミング中に停止や割り込み送信が可能で、ACP は会話プレフィックスが一致するセッションを LRU キャッシュで再利用し、キャンセル時は session/cancel を送信します。",
      "s5.l3Label": "Show State & 手動 Compact",
      "s5.l3Text":
        "Show State パネルでキャラクター共有の価値観 (Values)、ルーム別の感情・信頼度・目標を確認でき、Compact ボタンで手動圧縮とトークン管理が行えます。",
      "s6.title": "6. ツール・承認ゲート・Skills・Embedding",
      "s6.l1Label": "承認ポリシー (Approval Policy)",
      "s6.l1Text":
        "ルーム/キャラクター別に bypass（すべて許可）、auto-detection（危険操作のみ確認）、request（毎回確認）を設定できます。",
      "s6.l2Label": "内蔵ツール & 作業ディレクトリ",
      "s6.l2Text":
        "ファイル操作、シェル実行（Working Directory ピッカー付き）、ナレッジアーカイブ、Loom アーティファクト、CDP ブラウザ、MCP サーバーを利用できます。",
      "s6.l3Label": "Knowledge & Skills",
      "s6.l3Text":
        "グローバルおよびワークスペースの SKILL.md とリソースパスをインデックスし、必要な場面でスキルを参照します。",
      "s6.l4Label": "Embeddings タブ",
      "s6.l4Text":
        "登録済みの OpenAI 互換プロバイダー (provider_id) や外部 /embeddings エンドポイントを接続して Bleve+HNSW ハイブリッド検索を有効にします。",
      "s7.title": "7. デスクトップトレイ・モバイル Web・ストレージ",
      "s7.p1":
        "Settings → Storage & Server タブで永続ストレージ、検索インデックス、Blob、モバイル Web リスナーを設定します。",
      "s7.l1Label": "組み合わせ可能なバックエンド",
      "s7.l1Text":
        "RDB（SQLite / PostgreSQL / MySQL）、検索（Bleve+HNSW / OpenSearch）、Blob（Local / S3）を自由に構成できます。",
      "s7.l2Label": "モバイル専用 Web 配信 (mobile_web)",
      "s7.l2Text": "Settings → Storage & Server で Mobile Web Server を有効にすると Rooms を使えます。既定のポートは 17071 です。接続先は Reachable Mobile Web URLs で確認できます。Rooms と承認操作にはログインなしでアクセスできるため、信頼できる LAN または VPN で利用してください。",
      "s7.l3Label": "ログイン時自動起動 (start_at_login)",
      "s7.l3Text": "デスクトップアプリはログイン時にトレイで起動できます。Automatic モードではモバイル Web の有効・無効に連動します。",
      "s8.title": "8. トラブルシューティング",
      "s8.l1Label": "Codex ACP 初回起動タイムアウト",
      "s8.l1Text":
        "初回 npx 実行はパッケージ取得に時間がかかることがあります。Init Timeout を 60s 以上にするか、事前に npm i -g @agentclientprotocol/codex-acp を実行してください。",
      "s8.l2Label": "Grok ACP 認証エラー (-32000 Authentication required)",
      "s8.l2Text":
        "ターミナルで grok にログインしたあと、Settings でプロバイダーを再保存してモデル一覧を更新してください。",
      "s8.l3Label": "ヘルス & モデル一覧の直接確認",
      "s8.l3Text":
        "GET /api/v1/health (status: ready) と GET /api/v1/models (providers・models 配列) で動作状態を確認できます。",
      "s8.codeTitle": "ローカルヘルス & プロバイダー取得確認",
      "footer.note": "Q v2 — ローカルファーストなキャラクター対話 & 自律ツールスタジオ",
      "footer.releases": "Releases",
    },
    "zh-cn": {
      "nav.aria": "主导航",
      "nav.home": "首页",
      "nav.architecture": "架构设计",
      "nav.guide": "使用指南",
      "nav.download": "下载",
      "nav.specs": "设计文档",
      "controls.langAria": "选择语言",
      "controls.themeAria": "切换主题",
      "controls.copy": "复制",
      "controls.copied": "已复制",
      "toc.aria": "指南目录",
      "toc.title": "手册目录",
      "toc.mobileSummary": "查看目录",
      "toc.quickstart": "1. 安装与快速开始",
      "toc.providers": "2. 模型提供方与角色映射",
      "toc.acp": "3. ACP 智能体接入",
      "toc.characters": "4. 角色与人设配置",
      "toc.rooms": "5. 房间运行、记忆与压缩",
      "toc.tools": "6. 工具、审批、Skills 与向量嵌入",
      "toc.mobileStorage": "7. 桌面托盘、移动端网页与存储",
      "toc.troubleshooting": "8. 常见问题排查",
      "hero.badge": "Q v2 官方用户手册",
      "hero.title": "Q Studio 使用指南与 ACP 集成说明",
      "hero.lead":
        "涵盖安装启动、HTTP 与 ACP 提供方配置、角色级模型/推理强度/ACP 模式绑定、审批门控工具及内置移动端网页托管的完整操作说明。",
      "s1.title": "1. 安装与快速开始",
      "s1.p1": "启动桌面应用，或启动 CLI 服务后在浏览器中打开 Q。全新的数据目录会创建可编辑的 User 用户身份和 Quincy 角色。",
      "s1.l1Label": "连接模型提供方",
      "s1.l1Text": "在 Settings → Providers 中添加并启用提供方。使用 API 时请准备所需的密钥；使用本地 CLI 或 ACP 时，请先安装代理并完成认证。",
      "s1.l2Label": "选择默认聊天模型",
      "s1.l2Text": "在 Settings → Models & Roles 中选择 Default Chat Model。",
      "s1.l3Label": "开始第一次对话",
      "s1.l3Text": "在 Rooms 中点击 New 创建 Direct 房间。选择用户身份和角色后发送消息。全新安装可以直接选择 User 和 Quincy。",
      "s1.codeTitle": "设置首次对话",
      "s1.downloadLink": "查看下载与 CLI 启动方法",
      "s2.title": "2. 模型提供方与全局角色配置",
      "s2.p1":
        "在左侧导航进入 Settings → Providers，可通过预设快速添加上游 HTTP API、本地 CLI 或 ACP 智能体，并自动保存与热重载。",
      "s2.thType": "类型",
      "s2.thExample": "支持对象",
      "s2.thAuth": "认证 / 运行方式",
      "s2.r1Ex": "OpenAI 兼容 API、OpenRouter、Anthropic、Gemini、xAI Grok",
      "s2.r1Auth":
        "仅在 api_key_env 中填写环境变量名（如 OPENAI_API_KEY、GEMINI_API_KEY），密钥不写入 config.json。",
      "s2.r2Ex": "本地 Codex CLI / ChatGPT OAuth 会话",
      "s2.r2Auth":
        "复用本地 CLI 登录态或 OAuth 会话，无需额外 API 密钥。",
      "s2.r3Ex": "AGY ACP、Codex ACP、Grok ACP 与自定义 ACP v1 智能体",
      "s2.r3Auth":
        "通过 stdio JSON-RPC 子进程连接，并在多轮对话中保持智能体会话。",
      "s2.p2":
        "保存后可在 Models & Roles 中查看发现的 prefix/model 模型、ACP 标识及支持的推理强度，并为 Chat、Memory、Recall Planner、Decisions 分配默认模型。",
      "s3.title": "3. ACP (Agent Client Protocol) v1 接入",
      "s3.p1": "ACP 是 Agent Client Protocol 的缩写。Q 将已安装的代理作为本地进程启动，并通过标准输入输出连接。可用模型和模式取决于代理报告的内容。",
      "s3.hPresets": "内置 ACP 预设一览",
      "s3.thPreset": "预设",
      "s3.thCmd": "默认 Command & Args",
      "s3.thNotes": "前置条件与说明",
      "s3.rAgy": "请先安装 Antigravity CLI 并完成认证。模型和模式列表取决于当前 CLI 报告的内容。",
      "s3.rCodex": "此预设通过 npx 启动 Codex ACP 适配器，需要 Node.js 和 npx。首次运行可能需要下载软件包，预设的初始化超时为 60 秒。",
      "s3.rGrok":
        "需先在终端完成 grok CLI 登录，否则 session/new 会返回认证错误。",
      "s3.rCustomCmd": "自定义命令与参数",
      "s3.rCustom":
        "支持任意遵循 ACP v1 stdio JSON-RPC 的可执行文件，可配置参数、KEY=VALUE 环境变量、工作目录与超时时间。",
      "s3.hPerm": "权限策略与工具执行边界",
      "s3.permInherit": "继承 Q 的有效审批策略。bypass 允许代理发出的权限请求；auto-detection 只自动允许 read、search、fetch、think；request 会拒绝 ACP 权限请求。",
      "s3.permForce":
        "按提供方统一允许或拒绝所有工具权限请求。",
      "s3.calloutTitle": "ACP 代理如何运行工具",
      "s3.calloutBody": "ACP 代理运行自己的工具，并将活动发送到 Q 的时间线。代理的权限请求由上述策略处理，Q 的审批卡片适用于 Q 的内置工具。",
      "s3.codeTitle": "llm.providers 中的 ACP 条目示例",
      "s4.title": "4. 角色与人设配置",
      "s4.p1":
        "在 Characters 页面中可管理用户人设 (User Personas) 与 AI 角色，并为每个角色独立绑定提供方、模型、推理强度和 ACP 模式。",
      "s4.step1Label": "Chat Provider Filter",
      "s4.step1Text":
        "选择 All providers 或特定提供方（ACP 项带有 [ACP] 标记），下方的 Chat Model Override 会自动按 prefix 过滤。",
      "s4.step2Label": "Chat Model Override",
      "s4.step2Text":
        "切换提供方时会自动保留匹配模型、切换为首个已发现模型，或允许自定义模型 ID。",
      "s4.step3Label": "Chat Reasoning Effort",
      "s4.step3Text":
        "随当前有效模型动态展示可用的推理强度（如 low、medium、high、xhigh、max、ultra），不支持时自动禁用。",
      "s4.step4Label": "ACP Mode（按需显示）",
      "s4.step4Text":
        "仅在选中 ACP 模型或 [ACP] 提供方时显示，可继承提供方默认值或指定具体模式。",
      "s4.p2":
        "长期/中期初始目标 (Initial Goals)、头像及针对单个角色的初印象与人设配置也在此页面维护。",
      "s5.title": "5. 房间运行、长期记忆与上下文压缩",
      "s5.p1":
        "在 Rooms 中创建 1:1 Direct 房间或多角色 Group 房间，进行对话与工作流协作。",
      "s5.l1Label": "Room Settings 覆盖",
      "s5.l1Text":
        "可在 Room Settings 中按房间覆盖 Chat Provider Filter、Chat Model Override、Chat Reasoning Effort 与 ACP Mode Override；Direct 房间默认可继承角色的 ACP 模式。",
      "s5.l2Label": "实时插话 (Intercept) 与会话复用",
      "s5.l2Text":
        "生成过程中可随时停止或插话；ACP 会通过 LRU 缓存复用匹配前缀的会话，并在取消时发送 session/cancel。",
      "s5.l3Label": "Show State 与手动 Compact",
      "s5.l3Text":
        "通过 Show State 面板查看角色共享价值观 (Values)、房间情绪与信任度及目标进度；点击 Compact 可手动压缩历史并控制 Token 用量。",
      "s6.title": "6. 工具、审批门控、Skills 与向量嵌入",
      "s6.l1Label": "审批策略 (Approval Policy)",
      "s6.l1Text":
        "按房间或角色配置 bypass（全部放行）、auto-detection（敏感操作请求确认）或 request（每次确认）。",
      "s6.l2Label": "内置工具与工作目录",
      "s6.l2Text":
        "支持文件读写、Shell 命令（带 Working Directory 选择弹窗）、知识归档、Loom 产物、CDP 浏览器控制及 MCP 服务器。",
      "s6.l3Label": "Knowledge & Skills",
      "s6.l3Text":
        "索引全局与工作区 SKILL.md 及其资源路径，按需加载专业技能上下文。",
      "s6.l4Label": "Embeddings 标签页",
      "s6.l4Text":
        "复用已配置的 OpenAI 兼容提供方 (provider_id) 或独立 /embeddings 地址，启用 Bleve+HNSW 混合检索召回。",
      "s7.title": "7. 桌面托盘、移动端网页与存储后端",
      "s7.p1":
        "在 Settings → Storage & Server 标签页配置权威数据库、搜索引擎、对象存储和移动端 Rooms 监听服务。",
      "s7.l1Label": "可组合存储架构",
      "s7.l1Text":
        "自由组合 RDB（SQLite / PostgreSQL / MySQL）、检索（Bleve+HNSW / OpenSearch）与 Blob（Local / S3）。",
      "s7.l2Label": "移动端专属网页 (mobile_web)",
      "s7.l2Text": "在 Settings → Storage & Server 中启用 Mobile Web Server，即可访问 Rooms。默认端口为 17071，访问地址见 Reachable Mobile Web URLs。无需登录即可访问 Rooms 和审批功能，请仅在可信 LAN 或 VPN 中使用。",
      "s7.l3Label": "开机自启 (start_at_login)",
      "s7.l3Text": "桌面应用可设为登录时在系统托盘中启动。在 Automatic 模式下，此设置随移动网页功能的开关变化。",
      "s8.title": "8. 常见问题排查",
      "s8.l1Label": "Codex ACP 首次启动超时",
      "s8.l1Text":
        "首次通过 npx 运行需下载依赖包，请将 Init Timeout 设为 60s 以上，或在终端预先执行 npm i -g @agentclientprotocol/codex-acp。",
      "s8.l2Label": "Grok ACP 认证失败 (-32000 Authentication required)",
      "s8.l2Text":
        "说明本地 grok CLI 尚未登录。请先在终端完成 grok 登录后，回到 Settings 重新保存提供方触发模型发现。",
      "s8.l3Label": "直接检查健康状态与模型目录",
      "s8.l3Text":
        "访问 GET /api/v1/health（status: ready）与 GET /api/v1/models（providers 与 models 数组）即可确认本地服务状态。",
      "s8.codeTitle": "检查本地健康状态与发现的提供方",
      "footer.note": "Q v2 — 本地优先的角色对话与自主工具工作室",
      "footer.releases": "Releases",
    },
  };

  const detectInitialLanguage = () => {
    try {
      const saved = localStorage.getItem("q-site-lang");
      if (saved && dict[saved]) return saved;
    } catch {}
    const navLang = (navigator.language || "").toLowerCase();
    if (navLang.startsWith("ja")) return "ja";
    if (navLang.startsWith("zh")) return "zh-cn";
    if (navLang.startsWith("en")) return "en";
    return "ko";
  };

  let currentLang = detectInitialLanguage();

  const applyLanguage = (lang) => {
    currentLang = dict[lang] ? lang : "ko";
    const strings = dict[currentLang];
    document.documentElement.lang = htmlLangMap[currentLang] || "ko";
    document.title = pageTitles[currentLang] || pageTitles.ko;

    document.querySelectorAll("[data-i18n]").forEach((el) => {
      const key = el.getAttribute("data-i18n");
      if (key && strings[key] !== undefined) {
        el.textContent = strings[key];
      }
    });

    document.querySelectorAll("[data-i18n-aria]").forEach((el) => {
      const key = el.getAttribute("data-i18n-aria");
      if (key && strings[key] !== undefined) {
        el.setAttribute("aria-label", strings[key]);
      }
    });

    const langSelect = document.getElementById("lang-select");
    if (langSelect) langSelect.value = currentLang;

    try {
      localStorage.setItem("q-site-lang", currentLang);
    } catch {}
  };

  // Theme management shared with landing page
  const themeOrder = ["system", "light", "dark"];
  let currentTheme = "system";
  try {
    const savedTheme = localStorage.getItem("q-site-theme");
    if (themeOrder.includes(savedTheme)) currentTheme = savedTheme;
  } catch {}

  const mediaQuery =
    typeof window.matchMedia === "function"
      ? window.matchMedia("(prefers-color-scheme: dark)")
      : null;

  const applyTheme = (theme) => {
    currentTheme = themeOrder.includes(theme) ? theme : "system";
    const isDark =
      currentTheme === "dark" || (currentTheme === "system" && Boolean(mediaQuery?.matches));
    document.documentElement.classList.toggle("dark", isDark);

    const iconSys = document.getElementById("theme-icon-system");
    const iconLight = document.getElementById("theme-icon-light");
    const iconDark = document.getElementById("theme-icon-dark");
    const label = document.getElementById("theme-label");

    if (iconSys) iconSys.hidden = currentTheme !== "system";
    if (iconLight) iconLight.hidden = currentTheme !== "light";
    if (iconDark) iconDark.hidden = currentTheme !== "dark";
    if (label) {
      label.textContent =
        currentTheme === "dark" ? "Dark" : currentTheme === "light" ? "Light" : "System";
    }

    try {
      localStorage.setItem("q-site-theme", currentTheme);
    } catch {}
  };

  mediaQuery?.addEventListener("change", () => {
    if (currentTheme === "system") applyTheme("system");
  });

  document.getElementById("lang-select")?.addEventListener("change", (event) => {
    applyLanguage(event.target.value);
  });

  document.getElementById("theme-toggle")?.addEventListener("click", () => {
    const idx = themeOrder.indexOf(currentTheme);
    applyTheme(themeOrder[(idx + 1) % themeOrder.length]);
  });

  // Copy buttons
  document.querySelectorAll("[data-copy-target]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const id = btn.getAttribute("data-copy-target");
      const target = id ? document.getElementById(id) : null;
      if (!target) return;
      try {
        await navigator.clipboard?.writeText(target.textContent || "");
        btn.textContent = dict[currentLang]["controls.copied"];
        setTimeout(() => {
          btn.textContent = dict[currentLang]["controls.copy"];
        }, 1600);
      } catch {}
    });
  });

  // Collapse mobile TOC after selecting a section and highlight active section
  const tocLinks = document.querySelectorAll(".docs-toc a");
  const mobileToc = document.querySelector(".docs-mobile-toc");
  const setActiveToc = (id) => {
    tocLinks.forEach((link) => {
      link.classList.toggle("is-active", link.getAttribute("href") === `#${id}`);
    });
  };

  tocLinks.forEach((link) => {
    link.addEventListener("click", () => {
      const href = link.getAttribute("href") || "";
      if (href.startsWith("#")) setActiveToc(href.slice(1));
      if (mobileToc && mobileToc.open) mobileToc.open = false;
    });
  });

  if (typeof IntersectionObserver === "function") {
    const sections = document.querySelectorAll(".docs-section[id]");
    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) {
            setActiveToc(entry.target.id);
            break;
          }
        }
      },
      { rootMargin: "-20% 0px -65% 0px", threshold: 0 },
    );
    sections.forEach((section) => observer.observe(section));
  }

  applyTheme(currentTheme);
  applyLanguage(currentLang);
})();
