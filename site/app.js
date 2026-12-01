(() => {
  const htmlLangMap = {
    ko: "ko",
    en: "en",
    ja: "ja",
    "zh-cn": "zh-CN",
  };

  const pageTitles = {
    home: {
      ko: "Q — Character-Chat-First AI Platform",
      en: "Q — Character-Chat-First AI Platform",
      ja: "Q — Character-Chat-First AI Platform",
      "zh-cn": "Q — Character-Chat-First AI Platform",
    },
    architecture: {
      ko: "Q v2 아키텍처 — 단일 인스턴스 코어 · 아웃박스 · ACP 실행 모델",
      en: "Q v2 Architecture — Single-Instance Core, Outbox & ACP Runtime",
      ja: "Q v2 アーキテクチャ — 単一コア・Outbox・ACP 実行モデル",
      "zh-cn": "Q v2 架构设计 — 单实例核心、Outbox 与 ACP 运行时",
    },
    download: {
      ko: "Q v2 다운로드 & 빠른 시작",
      en: "Q v2 Download & Quick Start",
      ja: "Q v2 ダウンロード & クイックスタート",
      "zh-cn": "Q v2 下载与快速开始",
    },
  };

  const dict = {
    ko: {
      "nav.aria": "주요 탐색",
      "nav.home": "홈",
      "nav.architecture": "아키텍처",
      "nav.guide": "가이드",
      "nav.download": "다운로드",
      "controls.langAria": "언어 선택",
      "controls.themeAria": "테마 전환",
      "controls.copy": "복사",
      "controls.copied": "복사됨",
      "hero.badge": "로컬 우선 · 데스크탑 & 내장 모바일 웹",
      "hero.title": "캐릭터 대화로 이어지는 자율 작업 스튜디오",
      "hero.lead":
        "Q v2는 1:1·멀티캐릭터 채팅 룸의 자연스러운 대화 경험 위에 장기 기억, 공유 가치관, 승인 게이트 기반 내장 도구, 데스크탑 트레이 자동 실행과 모바일 전용 웹 호스팅을 하나로 결합합니다.",
      "hero.ctaDownload": "다운로드 · 빠른 시작",
      "hero.ctaGuide": "매뉴얼 · ACP 가이드",
      "hero.ctaSource": "GitHub (v2 브랜치)",
      "hero.chip1": "Go 코어 + Wails v3 데스크탑",
      "hero.chip2": "SQLite · PostgreSQL · MySQL",
      "hero.chip3": "Bleve+HNSW · OpenSearch",
      "preview.aria": "Q Studio UI 미리보기",
      "preview.tabAria": "UI 보기 모드",
      "preview.tabDesktop": "Desktop Studio",
      "preview.tabMobile": "Mobile Rooms",
      "preview.room1Title": "빌드 & 점검 룸",
      "preview.room2Title": "설계 브리핑",
      "preview.room3Title": "새벽 작업실",
      "preview.showState": "Show State",
      "preview.userMsg": "테스트 상태 확인하고 배포 전 체크리스트 정리해줘.",
      "preview.activity": "Thinking · 2 tool calls · Details",
      "preview.botMsg":
        "핵심 패키지 테스트는 모두 통과했습니다. 최종 패키지 검증 커맨드만 승인해 주시면 바로 실행할게요.",
      "preview.approvalTitle": "승인 요청: run_command",
      "preview.approve": "Approve",
      "preview.reject": "Reject",
      "preview.mobileUser": "방금 푸시한 커밋 반영됐어?",
      "preview.mobileBot":
        "네, v2 브랜치에 반영됐고 17071 모바일 포트에서 바로 대화 이어가고 있어요.",
      "preview.mobileInput": "메시지를 입력하세요…",
      "features.title": "캐릭터성과 실행력을 동시에 설계한 구조",
      "features.lead":
        "단순한 챗봇 UI가 아니라, 영속 기억과 가치관을 유지한 채 실제 파일·셸·브라우저·MCP·ACP 에이전트를 다루는 통합 런타임입니다.",
      "features.f1Title": "1:1 및 멀티캐릭터 룸",
      "features.f1Body":
        "채팅 버블 기반 대화, 실시간 끼어들기·중단(Intercept), observedBy 기반 발화 인지 분리, Decisions 기반 그룹 턴 스케줄링을 지원합니다.",
      "features.f2Title": "캐릭터 단위 가치관 · 기억",
      "features.f2Body":
        "가치관(Values)은 캐릭터 단위로 공유·병합(Rebase)되고, 감정(Self Affect)과 관계 신뢰도는 룸별로 독립 축적되며 접두사 캐시를 유지합니다.",
      "features.f3Title": "내장 도구 & 승인 게이트",
      "features.f3Body":
        "파일·셸(Working Directory 탐색 팝업 지원)·지식 아카이브·Loom 아티팩트·Skills·CDP 브라우저·MCP 도구를 bypass / auto-detection / request 정책으로 제어합니다.",
      "features.f4Title": "데스크탑 앱 & 모바일 웹 호스팅",
      "features.f4Body":
        "Wails v3 트레이 데스크탑 앱 안에서 Listen IP·Port·On/Off를 재시작 없이 전환하며, 모바일 리스너는 Rooms 전용 UI만 안전하게 노출하고 부팅 자동 실행과 연동됩니다.",
      "features.f5Title": "조합 가능한 스토리지",
      "features.f5Body":
        "RDB(SQLite · PostgreSQL · MySQL), 검색(Bleve + HNSW · OpenSearch), Blob(Local · S3)을 자유롭게 조합하고 아웃박스 기반으로 동기화합니다.",
      "features.f6Title": "ACP 에이전트 & 통합 CLI",
      "features.f6Body":
        "AGY · Codex · Grok 등 ACP v1 stdio 에이전트를 캐릭터/룸에 직접 연결하고, 웹 자산이 임베드된 q·q-desktop과 독립 llm-provider·cdp-q-driver CLI를 함께 제공합니다.",
      "explore.title": "자세히 살펴보기",
      "explore.lead":
        "각 탭 전용 페이지에서 시스템 설계, ACP·캐릭터 설정 매뉴얼, OS별 설치 방법을 확인할 수 있습니다.",
      "explore.c1Title": "아키텍처",
      "explore.c1Body":
        "단일 인스턴스 코어 파이프라인, RDB + 아웃박스 검색 색인, 캐릭터 가치관·기억 분리, ACP 에이전트 실행 경계를 정리합니다.",
      "explore.c1Cta": "아키텍처 보기 →",
      "explore.c2Title": "사용자 매뉴얼 · ACP 가이드",
      "explore.c2Body":
        "AGY · Codex · Grok ACP 프리셋 연결, 캐릭터별 프로바이더 필터·추론 강도·모드 지정, 승인 게이트와 문제 해결 방법을 안내합니다.",
      "explore.c2Cta": "가이드 읽기 →",
      "explore.c3Title": "다운로드 & 빠른 시작",
      "explore.c3Body":
        "Windows · macOS · Linux 릴리스 패키지, 소스 빌드 커맨드, CLI 실행 플래그와 기본 config.json 템플릿을 제공합니다.",
      "explore.c3Cta": "다운로드로 이동 →",
      "arch.title": "단일 인스턴스 인프로세스 아키텍처",
      "arch.lead":
        "동일한 Go 코어(pkg/app)를 CLI 서버와 Wails v3 데스크탑 셸이 공유하고, 설정 변경과 스토리지 색인을 즉시 반영합니다.",
      "arch.s1Title": "Room & Context",
      "arch.s1Desc": "페르소나, 캐릭터 스냅샷, 공유 가치관과 기억 회상 컨텍스트를 조합합니다.",
      "arch.s2Title": "Tool & Approval",
      "arch.s2Desc": "Decisions 위험도 판정으로 필요 시에만 사용자 승인과 질문을 요청합니다.",
      "arch.s3Title": "State & Outbox",
      "arch.s3Desc":
        "RDB 트랜잭션 커밋 후 아웃박스 워커가 검색·벡터 색인과 가치관 갱신을 비동기로 처리합니다.",
      "arch.s4Title": "Desktop & Mobile Web",
      "arch.s4Desc":
        "트레이 데스크탑 앱이 부팅 시 자동 실행되며 설정된 IP·포트로 모바일 Rooms 웹을 즉시 서빙합니다.",
      "arch.g1": "바이너리 & 패키지",
      "arch.g2": "스토리지 백엔드",
      "arch.g3": "프론트엔드 스택",
      "archPage.badge": "Q v2 시스템 설계",
      "archPage.docsBtn": "GitHub ADR · 스펙 보기",
      "archPage.flowTitle": "턴 실행 및 데이터 흐름",
      "archPage.flowLead":
        "사용자 메시지 입력부터 기억 회상, 도구/ACP 실행, 아웃박스 비동기 반영까지의 4단계 파이프라인입니다.",
      "archPage.deepTitle": "핵심 서브시스템 설계",
      "archPage.deepLead":
        "ADR과 스펙에 정의된 데이터 권위, 기억 범위, 도구 게이트, ACP 연동 경계입니다.",
      "archPage.d1Title": "권위 RDB + 아웃박스 비동기 색인",
      "archPage.d1Body":
        "모든 메시지, 승인 상태, 가치관 갱신은 SQLite · PostgreSQL · MySQL 단일 트랜잭션에 먼저 기록됩니다. 아웃박스 워커가 Bleve+HNSW 또는 OpenSearch 색인을 지연 동기화해 장애 시에도 원본 일관성을 보장합니다.",
      "archPage.d2Title": "캐릭터 가치관 · 룸 감정 분리 & 프리픽스 캐시",
      "archPage.d2Body":
        "가치관(Values)은 캐릭터 ID 기준으로 룸 간 공유·리베이스(Rebase)되고, Self Affect와 관계 신뢰도는 룸 단위로 유지됩니다. 시스템 프리픽스와 수동 Compact 요약을 분리해 프롬프트 캐시 적중률을 지킵니다.",
      "archPage.d3Title": "Decisions 승인 게이트 & 모바일 경계",
      "archPage.d3Body":
        "셸·파일·CDP 브라우저 등 7개 도구군은 auto-detection 시 Decisions 모델의 위험도 판정을 거쳐 사용자 승인을 요청합니다. 모바일 웹 리스너(17071)는 Rooms 전용 라우트만 노출하고 관리자·설정 API를 차단합니다.",
      "archPage.d4Title": "ACP v1 Stdio 클라이언트 & 세션 재사용",
      "archPage.d4Body":
        "pkg/llm/providers/acp는 외부 라이브러리 없이 AGY · Codex · Grok 등의 stdio JSON-RPC 에이전트를 실행합니다. tool_calling: false로 게이트웨이에 등록해 Q의 내장 루프와 충돌하지 않으며, LRU 세션 캐시로 2턴 이상 대화를 이어갑니다.",
      "dl.title": "다운로드 및 빠른 시작",
      "dl.lead":
        "GitHub Releases에서 OS별 데스크탑 설치 파일과 포터블 바이너리 묶음을 받거나, 소스에서 바로 빌드할 수 있습니다.",
      "dl.winDesc": "NSIS 설치 프로그램(트레이 · 로그인 자동 실행 지원) 및 포터블 ZIP 제공",
      "dl.macDesc": "Apple Silicon(arm64) 데스크탑 DMG 앱 번들 및 포터블 tar.gz 제공",
      "dl.linuxDesc": "amd64용 DEB/RPM 패키지(GTK4/WebKitGTK) 및 포터블 tar.gz 제공",
      "dl.button": "최신 릴리스 보기",
      "dl.code1Title": "소스 빌드 및 실행",
      "dl.code2Title": "모바일 웹 호스팅 & 부팅 자동 시작 (~/.q/config.json)",
      "dlPage.badge": "Q v2 릴리스 & 소스 빌드",
      "dlPage.osTitle": "OS별 릴리스 패키지",
      "dlPage.osLead": "웹 UI 자산이 바이너리에 임베드되어 있어 별도 런타임 설치 없이 바로 실행됩니다.",
      "dlPage.cliTitle": "실행 플래그 및 초기 ACP 설정",
      "dlPage.cliLead": "설치 후 Settings → Providers에서 프리셋을 클릭하거나 config.json에 직접 추가할 수 있습니다.",
      "dlPage.thFlag": "플래그 / 경로",
      "dlPage.thDefault": "기본값",
      "dlPage.thDesc": "설명",
      "dlPage.r1Desc": "설정(config.json), 데이터베이스, 로컬 Blob 저장 경로를 지정합니다.",
      "dlPage.r2Desc": "Q 스튜디오 웹 UI와 HTTP API 리스닝 주소를 지정합니다.",
      "dlPage.r3Desc": "데스크탑 앱을 창 없이 시스템 트레이 백그라운드로 즉시 실행합니다.",
      "footer.note": "Q v2 — 로컬 우선 캐릭터 대화 & 자율 도구 스튜디오",
      "footer.releases": "Releases",
      "footer.specs": "설계 문서",
    },
    en: {
      "nav.aria": "Primary navigation",
      "nav.home": "Home",
      "nav.architecture": "Architecture",
      "nav.guide": "Guide",
      "nav.download": "Download",
      "controls.langAria": "Select language",
      "controls.themeAria": "Switch theme",
      "controls.copy": "Copy",
      "controls.copied": "Copied",
      "hero.badge": "Local-First · Desktop & Built-In Mobile Web",
      "hero.title": "A Character-Chat-First AI Studio Built for Real Work",
      "hero.lead":
        "Q v2 combines 1:1 and multi-actor chat rooms with persistent memories, character-scoped values, approval-gated tools, boot-ready desktop tray hosting, and a dedicated Rooms-only mobile web endpoint.",
      "hero.ctaDownload": "Download & Quick Start",
      "hero.ctaGuide": "Manual & ACP Guide",
      "hero.ctaSource": "GitHub (v2 branch)",
      "hero.chip1": "Go Core + Wails v3 Desktop",
      "hero.chip2": "SQLite · PostgreSQL · MySQL",
      "hero.chip3": "Bleve+HNSW · OpenSearch",
      "preview.aria": "Q Studio UI preview",
      "preview.tabAria": "UI view mode",
      "preview.tabDesktop": "Desktop Studio",
      "preview.tabMobile": "Mobile Rooms",
      "preview.room1Title": "Build & Verify Room",
      "preview.room2Title": "Design Briefing",
      "preview.room3Title": "Late Night Workshop",
      "preview.showState": "Show State",
      "preview.userMsg": "Check the test suite and summarize the pre-release checklist.",
      "preview.activity": "Thinking · 2 tool calls · Details",
      "preview.botMsg":
        "Core package tests are green. Approve the final verification command and I will run it now.",
      "preview.approvalTitle": "Approval Required: run_command",
      "preview.approve": "Approve",
      "preview.reject": "Reject",
      "preview.mobileUser": "Did the latest commit land cleanly?",
      "preview.mobileBot":
        "Yes — pushed to v2, and this chat is running live from the mobile listener on port 17071.",
      "preview.mobileInput": "Write a message…",
      "features.title": "Designed for Persona Continuity and Autonomous Execution",
      "features.lead":
        "More than a chat wrapper: Q keeps memories, affect, and values coherent across turns while operating files, shells, browsers, MCP servers, and ACP agents safely.",
      "features.f1Title": "1:1 & Multi-Character Rooms",
      "features.f1Body":
        "Supports bubble timelines, live mid-turn cut-ins and stops, observedBy perceptual isolation, and Decisions-guided multi-actor turn scheduling.",
      "features.f2Title": "Character-Scoped Values & Memory",
      "features.f2Body":
        "Consolidated values are shared and rebased at the character level across rooms, while self affect and relationship trust remain per-room with append-only prompt caching.",
      "features.f3Title": "7 Tool Families & Approval Gate",
      "features.f3Body":
        "Controls files, shell commands (with interactive Working Directory picker), archive search, Loom artifacts, skills, CDP browser automation, and MCP via bypass / auto-detection / request policies.",
      "features.f4Title": "Desktop App & Live Mobile Hosting",
      "features.f4Body":
        "Configure Listen IP, Port, On/Off, and launch-at-login inside the Wails v3 desktop app without restarting; the mobile listener exposes only Rooms UI and APIs.",
      "features.f5Title": "Composable Storage",
      "features.f5Body":
        "Mix and match SQLite, PostgreSQL, or MySQL for authority, Bleve+HNSW or OpenSearch for recall/search, and local or S3 blob storage with transactional outbox sync.",
      "features.f6Title": "ACP Agents & Standalone CLIs",
      "features.f6Body":
        "Connect AGY, Codex, Grok, and custom ACP v1 stdio agents per character or room alongside embedded q / q-desktop binaries and standalone llm-provider / cdp-q-driver CLIs.",
      "explore.title": "Explore Q v2",
      "explore.lead":
        "Jump directly into dedicated pages for system architecture, the full ACP user manual, or OS installers.",
      "explore.c1Title": "Architecture",
      "explore.c1Body":
        "Inspect the single-instance pipeline, RDB + outbox indexing, character-scoped memory boundaries, and ACP agent runtime isolation.",
      "explore.c1Cta": "View Architecture →",
      "explore.c2Title": "User Manual & ACP Guide",
      "explore.c2Body":
        "Step-by-step instructions for AGY / Codex / Grok ACP presets, character provider filters, reasoning efforts, ACP modes, and troubleshooting.",
      "explore.c2Cta": "Read the Guide →",
      "explore.c3Title": "Download & Quick Start",
      "explore.c3Body":
        "Get Windows, macOS, and Linux packages, build commands from source, CLI flags, and starter config.json snippets.",
      "explore.c3Cta": "Go to Downloads →",
      "arch.title": "Single-Instance In-Process Architecture",
      "arch.lead":
        "Both cmd/q and the Wails v3 desktop shell embed pkg/app in-process, hot-reloading providers, listeners, and indexes live.",
      "arch.s1Title": "Room & Context",
      "arch.s1Desc": "Assembles persona, character snapshots, shared values, and recalled memories.",
      "arch.s2Title": "Tool & Approval",
      "arch.s2Desc": "Uses Decisions risk checks to gate sensitive actions or ask clarifying questions.",
      "arch.s3Title": "State & Outbox",
      "arch.s3Desc":
        "Commits turns atomically to RDB while outbox workers update search/vector indexes and character values.",
      "arch.s4Title": "Desktop & Mobile Web",
      "arch.s4Desc":
        "Starts minimized to the system tray at login and serves the Rooms-only mobile endpoint on your chosen IP and port.",
      "arch.g1": "Binaries & Packages",
      "arch.g2": "Storage Backends",
      "arch.g3": "Frontend Stack",
      "archPage.badge": "Q v2 System Design",
      "archPage.docsBtn": "View GitHub ADRs & Specs",
      "archPage.flowTitle": "Turn Execution & Data Flow",
      "archPage.flowLead":
        "A four-stage pipeline from prompt assembly and Decisions gating through transactional commits and asynchronous outbox indexing.",
      "archPage.deepTitle": "Core Subsystem Boundaries",
      "archPage.deepLead":
        "How storage authority, persona memory scoping, tool approvals, and ACP subprocesses fit together.",
      "archPage.d1Title": "Authoritative RDB + Outbox Indexing",
      "archPage.d1Body":
        "Messages, tool approvals, and consolidated values commit atomically to SQLite, PostgreSQL, or MySQL first. Background outbox workers update Bleve+HNSW or OpenSearch indexes asynchronously.",
      "archPage.d2Title": "Character Values vs. Room Affect & Prefix Caching",
      "archPage.d2Body":
        "Values are shared and rebased by character ID across rooms, while Self Affect and relationship trust remain per-room alongside append-only prompt prefixes and manual compaction summaries.",
      "archPage.d3Title": "Decisions Approval Gate & Mobile Boundary",
      "archPage.d3Body":
        "In auto-detection mode, sensitive tool calls pass a Decisions risk check before prompting the user. The mobile listener (17071) mounts only Rooms APIs and UI, excluding admin or settings routes.",
      "archPage.d4Title": "ACP v1 Stdio Client & Session Reuse",
      "archPage.d4Body":
        "pkg/llm/providers/acp spawns AGY, Codex, Grok, and custom ACP agents over stdio JSON-RPC with zero external deps, registers tool_calling: false to avoid double loops, and reuses sessions via an LRU prefix cache.",
      "dl.title": "Download & Quick Start",
      "dl.lead":
        "Grab OS installers or portable archives from GitHub Releases, or build directly from the v2 branch.",
      "dl.winDesc": "Includes NSIS setup installer (with tray & autostart) and portable ZIP archives.",
      "dl.macDesc": "Provides Apple Silicon (arm64) DMG app bundle and portable tar.gz archive.",
      "dl.linuxDesc": "Provides amd64 DEB/RPM packages (GTK4/WebKitGTK) and portable tar.gz archive.",
      "dl.button": "View Latest Release",
      "dl.code1Title": "Build & Run from Source",
      "dl.code2Title": "Mobile Hosting & Boot Autostart (~/.q/config.json)",
      "dlPage.badge": "Q v2 Releases & Source Build",
      "dlPage.osTitle": "OS Release Packages",
      "dlPage.osLead": "Each binary embeds the production React UI so no external web runtime is required to run Q.",
      "dlPage.cliTitle": "CLI Flags & Startup Options",
      "dlPage.cliLead": "Use runtime flags for isolated data directories or custom ports, then configure ACP presets inside Settings → Providers.",
      "dlPage.thFlag": "Flag / Path",
      "dlPage.thDefault": "Default",
      "dlPage.thDesc": "Description",
      "dlPage.r1Desc": "Directory for config.json, SQLite/Bleve indexes, and local blob storage.",
      "dlPage.r2Desc": "HTTP listen host and port for Q Studio and local REST/SSE APIs.",
      "dlPage.r3Desc": "Starts q-desktop minimized directly in the system tray at login.",
      "footer.note": "Q v2 — Local-first character chat & autonomous tool studio",
      "footer.releases": "Releases",
      "footer.specs": "Specs",
    },
    ja: {
      "nav.aria": "メインナビゲーション",
      "nav.home": "ホーム",
      "nav.architecture": "アーキテクチャ",
      "nav.guide": "ガイド",
      "nav.download": "ダウンロード",
      "controls.langAria": "言語を選択",
      "controls.themeAria": "テーマを切り替え",
      "controls.copy": "コピー",
      "controls.copied": "コピー済み",
      "hero.badge": "ローカルファースト · デスクトップ & 内蔵モバイルWeb",
      "hero.title": "キャラクター対話で進める自律作業スタジオ",
      "hero.lead":
        "Q v2 は 1対1・マルチキャラクタールームの自然な会話体験に、長期記憶・共有価値観・承認ゲート付き内蔵ツール・起動時トレイ常駐とモバイル専用Webホスティングを統合した AI プラットフォームです。",
      "hero.ctaDownload": "ダウンロード & クイックスタート",
      "hero.ctaGuide": "マニュアル · ACP ガイド",
      "hero.ctaSource": "GitHub (v2 ブランチ)",
      "hero.chip1": "Go コア + Wails v3 デスクトップ",
      "hero.chip2": "SQLite · PostgreSQL · MySQL",
      "hero.chip3": "Bleve+HNSW · OpenSearch",
      "preview.aria": "Q Studio UI プレビュー",
      "preview.tabAria": "UI 表示モード",
      "preview.tabDesktop": "Desktop Studio",
      "preview.tabMobile": "Mobile Rooms",
      "preview.room1Title": "ビルド & 点検ルーム",
      "preview.room2Title": "設計ブリーフィング",
      "preview.room3Title": "深夜の作業室",
      "preview.showState": "Show State",
      "preview.userMsg": "テスト状態を確認して、リリース前のチェックリストをまとめて。",
      "preview.activity": "Thinking · 2 tool calls · Details",
      "preview.botMsg":
        "主要パッケージのテストはすべて通過しました。最終検証コマンドを承認いただければ実行します。",
      "preview.approvalTitle": "承認リクエスト: run_command",
      "preview.approve": "Approve",
      "preview.reject": "Reject",
      "preview.mobileUser": "さっきプッシュしたコミット反映された？",
      "preview.mobileBot":
        "はい、v2 ブランチに反映され、17071 番ポートのモバイルWebからそのまま会話を続けられます。",
      "preview.mobileInput": "メッセージを入力…",
      "features.title": "キャラクターの一貫性と実行力を両立した設計",
      "features.lead":
        "単なるチャット UI ではなく、長期記憶や感情・価値観を保ちながら実際のファイル・シェル・ブラウザ・MCP・ACP エージェントを安全に操作します。",
      "features.f1Title": "1対1 & マルチキャラクタールーム",
      "features.f1Body":
        "チャットバブル中心の対話、ターン途中の割り込み・停止 (Intercept)、observedBy による認知分離、Decisions に基づく複数アクターのターン制御に対応します。",
      "features.f2Title": "キャラクター単位の価値観・記憶",
      "features.f2Body":
        "統合された価値観 (Values) はキャラクター単位でルーム横断に共有・リベースされ、感情 (Self Affect) と信頼関係はルームごとに蓄積されます。",
      "features.f3Title": "内蔵ツール & 承認ゲート",
      "features.f3Body":
        "ファイル・シェル（作業ディレクトリ選択ダイアログ付き）・アーカイブ検索・Loom アーティファクト・Skills・CDP ブラウザ・MCP を bypass / auto-detection / request で制御します。",
      "features.f4Title": "デスクトップアプリ & モバイルWeb配信",
      "features.f4Body":
        "Wails v3 トレイアプリ内から Listen IP・ポート・On/Off を再起動なしで切り替えでき、モバイル向けには Rooms 専用UIのみを公開し起動時自動実行と連携します。",
      "features.f5Title": "組み合わせ可能なストレージ",
      "features.f5Body":
        "権威 RDB (SQLite · PostgreSQL · MySQL)、検索 (Bleve + HNSW · OpenSearch)、Blob (Local · S3) を柔軟に構成し Outbox で非同期同期します。",
      "features.f6Title": "ACP エージェント & 独立 CLI",
      "features.f6Body":
        "AGY・Codex・Grok などの ACP v1 stdio エージェントをキャラクターやルームに直接接続でき、Web 組み込みの q・q-desktop と独立 llm-provider・cdp-q-driver CLI も提供します。",
      "explore.title": "各ページで詳しく確認",
      "explore.lead":
        "タブごとの専用ページでシステムアーキテクチャ、ACP・キャラクター設定マニュアル、OS 別パッケージを確認できます。",
      "explore.c1Title": "アーキテクチャ",
      "explore.c1Body":
        "単一インスタンスの処理パイプライン、RDB + Outbox 検索同期、キャラクター価値観とルーム感情の分離、ACP 実行境界を解説します。",
      "explore.c1Cta": "アーキテクチャを見る →",
      "explore.c2Title": "ユーザーマニュアル · ACP ガイド",
      "explore.c2Body":
        "AGY・Codex・Grok ACP プリセット設定、キャラクター別プロバイダー絞り込み・推論強度・モード設定とトラブルシュートを掲載。",
      "explore.c2Cta": "ガイドを読む →",
      "explore.c3Title": "ダウンロード & クイックスタート",
      "explore.c3Body":
        "Windows・macOS・Linux インストーラー、ソースからのビルド手順、CLI フラグと基本 config.json 例を確認できます。",
      "explore.c3Cta": "ダウンロードへ →",
      "arch.title": "シングルインスタンス・インプロセス構成",
      "arch.lead":
        "CLI サーバーと Wails v3 デスクトップシェルが同じ Go コア (pkg/app) を共有し、設定変更やインデックス更新を即時反映します。",
      "arch.s1Title": "Room & Context",
      "arch.s1Desc": "ペルソナ、キャラクタースナップショット、共有価値観と想起記憶を組み立てます。",
      "arch.s2Title": "Tool & Approval",
      "arch.s2Desc": "Decisions のリスク判定により必要な場面でのみ承認や質問を要求します。",
      "arch.s3Title": "State & Outbox",
      "arch.s3Desc":
        "RDB トランザクション確定後、Outbox ワーカーが検索インデックスと価値観を非同期更新します。",
      "arch.s4Title": "Desktop & Mobile Web",
      "arch.s4Desc":
        "ログイン時にトレイへ自動起動し、設定された IP とポートで Rooms 専用モバイルWebを配信します。",
      "arch.g1": "バイナリ & パッケージ",
      "arch.g2": "ストレージバックエンド",
      "arch.g3": "フロントエンド",
      "archPage.badge": "Q v2 システム設計",
      "archPage.docsBtn": "GitHub ADR · 仕様を見る",
      "archPage.flowTitle": "ターン実行 & データフロー",
      "archPage.flowLead":
        "入力プロンプトの組み立てから Decisions 判定、RDB トランザクション確定、Outbox 非同期索引までの 4 段階パイプラインです。",
      "archPage.deepTitle": "主要サブシステムの境界設計",
      "archPage.deepLead":
        "データ権威、記憶スコープ、ツール承認、ACP サブプロセス分離の設計方針です。",
      "archPage.d1Title": "権威 RDB + Outbox 非同期インデックス",
      "archPage.d1Body":
        "すべての会話ターン、承認状態、統合された価値観は SQLite・PostgreSQL・MySQL に先行コミットされ、Outbox ワーカーが Bleve+HNSW や OpenSearch へ非同期反映します。",
      "archPage.d2Title": "キャラクター価値観 vs ルーム感情 & プレフィックスキャッシュ",
      "archPage.d2Body":
        "価値観 (Values) はキャラクター ID 単位でルーム横断に共有・リベースされ、感情と信頼度はルーム単位で保持しつつ追記型プレフィックスキャッシュを維持します。",
      "archPage.d3Title": "Decisions 承認ゲート & モバイル配信境界",
      "archPage.d3Body":
        "auto-detection 時は Decisions モデルがツールリスクを判定し、危険操作のみユーザーへ承認を求めます。モバイル配信 (17071) は Rooms UI と関連 API のみを公開します。",
      "archPage.d4Title": "ACP v1 Stdio クライアント & セッション再利用",
      "archPage.d4Body":
        "pkg/llm/providers/acp は外部依存なしで AGY・Codex・Grok 等の stdio JSON-RPC エージェントを起動し、tool_calling: false 登録と LRU キャッシュでマルチターンを高速継続します。",
      "dl.title": "ダウンロード & クイックスタート",
      "dl.lead":
        "GitHub Releases から各 OS 向けインストーラーやポータブルアーカイブを取得するか、v2 ブランチから直接ビルドできます。",
      "dl.winDesc": "NSIS インストーラー（トレイ・自動起動対応）およびポータブル ZIP を提供",
      "dl.macDesc": "Apple Silicon (arm64) 向け DMG アプリバンドルおよび tar.gz を提供",
      "dl.linuxDesc": "amd64 向け DEB/RPM パッケージ (GTK4/WebKitGTK) と tar.gz を提供",
      "dl.button": "最新リリースを見る",
      "dl.code1Title": "ソースからのビルド & 実行",
      "dl.code2Title": "モバイルWeb配信 & 自動起動 (~/.q/config.json)",
      "dlPage.badge": "Q v2 リリース & ソースビルド",
      "dlPage.osTitle": "OS 別リリース一覧",
      "dlPage.osLead": "ビルド済み React UI がバイナリに埋め込まれており単体ですぐ起動します。",
      "dlPage.cliTitle": "CLI フラグ & 起動オプション",
      "dlPage.cliLead": "テスト環境を分離したい場合はフラグを指定し、起動後は Settings → Providers で ACP プリセットを追加できます。",
      "dlPage.thFlag": "フラグ / パス",
      "dlPage.thDefault": "既定値",
      "dlPage.thDesc": "説明",
      "dlPage.r1Desc": "config.json、データベース、ローカル Blob の保存ディレクトリを指定します。",
      "dlPage.r2Desc": "Q Studio Web UI と HTTP API の待受アドレスを指定します。",
      "dlPage.r3Desc": "デスクトップアプリをウィンドウ非表示のままシステムトレイへ常駐起動します。",
      "footer.note": "Q v2 — ローカルファーストなキャラクター対話 & 自律ツールスタジオ",
      "footer.releases": "Releases",
      "footer.specs": "設計ドキュメント",
    },
    "zh-cn": {
      "nav.aria": "主导航",
      "nav.home": "首页",
      "nav.architecture": "架构设计",
      "nav.guide": "使用指南",
      "nav.download": "下载安装",
      "controls.langAria": "选择语言",
      "controls.themeAria": "切换主题",
      "controls.copy": "复制",
      "controls.copied": "已复制",
      "hero.badge": "本地优先 · 桌面端与内置移动端网页",
      "hero.title": "以角色对话为核心的自主任务工作室",
      "hero.lead":
        "Q v2 将一对一与多角色聊天室的自然互动，与长期记忆、角色级共享价值观、审批门控内置工具、桌面托盘开机自启以及移动端专属网页托管融为一体。",
      "hero.ctaDownload": "下载与快速开始",
      "hero.ctaGuide": "使用手册 · ACP 指南",
      "hero.ctaSource": "GitHub (v2 分支)",
      "hero.chip1": "Go 核心 + Wails v3 桌面端",
      "hero.chip2": "SQLite · PostgreSQL · MySQL",
      "hero.chip3": "Bleve+HNSW · OpenSearch",
      "preview.aria": "Q Studio 界面预览",
      "preview.tabAria": "界面预览模式",
      "preview.tabDesktop": "Desktop Studio",
      "preview.tabMobile": "Mobile Rooms",
      "preview.room1Title": "构建与巡检房间",
      "preview.room2Title": "架构评审会",
      "preview.room3Title": "深夜工作台",
      "preview.showState": "Show State",
      "preview.userMsg": "检查一下测试状态，并整理发布前核对清单。",
      "preview.activity": "Thinking · 2 tool calls · Details",
      "preview.botMsg":
        "核心模块测试已全部通过。请批准最后的打包校验命令，我立刻执行。",
      "preview.approvalTitle": "需要审批: run_command",
      "preview.approve": "Approve",
      "preview.reject": "Reject",
      "preview.mobileUser": "刚才推送的提交已经生效了吗？",
      "preview.mobileBot":
        "是的，已推送到 v2 分支，当前正在通过 17071 移动端端口实时对话。",
      "preview.mobileInput": "输入消息…",
      "features.title": "兼顾角色连续性与工具执行力的设计",
      "features.lead":
        "不只是聊天外壳，而是在保持记忆、情绪与价值观连贯的同时，安全操作文件、终端、浏览器、MCP 与 ACP 智能体的集成运行时。",
      "features.f1Title": "一对一与多角色房间",
      "features.f1Body":
        "支持气泡时间线对话、回合中实时插话与中断 (Intercept)、基于 observedBy 的感知隔离以及由 Decisions 驱动的多角色轮次调度。",
      "features.f2Title": "角色级价值观与长期记忆",
      "features.f2Body":
        "沉淀后的价值观 (Values) 按角色在多个房间间共享与变基合并，自我情绪与信任关系则按房间独立累积并保持前缀缓存。",
      "features.f3Title": "内置工具与审批门控",
      "features.f3Body":
        "通过 bypass / auto-detection / request 策略管控文件、Shell（支持弹窗浏览工作目录）、知识归档、Loom 产物、Skills、CDP 浏览器与 MCP 工具。",
      "features.f4Title": "桌面端托管与移动端网页",
      "features.f4Body":
        "在 Wails v3 托盘桌面应用中免重启切换监听 IP、端口与开关；移动端监听器仅开放 Rooms 专属界面并支持随系统启动。",
      "features.f5Title": "可组合存储后端",
      "features.f5Body":
        "自由组合 SQLite / PostgreSQL / MySQL 权威库、Bleve+HNSW / OpenSearch 检索引擎以及本地 / S3 对象存储，通过 Outbox 异步同步。",
      "features.f6Title": "ACP 智能体与独立 CLI",
      "features.f6Body":
        "支持为角色或房间接入 AGY、Codex、Grok 等 ACP v1 stdio 智能体，同时提供内嵌前端的 q / q-desktop 以及独立的 llm-provider、cdp-q-driver CLI。",
      "explore.title": "按板块深入阅读",
      "explore.lead":
        "每个导航标签均对应独立页面，分别覆盖系统架构、ACP 与角色操作手册以及安装包下载。",
      "explore.c1Title": "架构设计",
      "explore.c1Body":
        "了解单实例核心流水线、RDB + Outbox 异步索引、角色价值观与房间情绪隔离以及 ACP 运行时边界。",
      "explore.c1Cta": "查看架构 →",
      "explore.c2Title": "用户手册 · ACP 指南",
      "explore.c2Body":
        "详解 AGY / Codex / Grok ACP 预设接入、角色提供方筛选、推理强度与模式选择、工具审批及排查方法。",
      "explore.c2Cta": "阅读指南 →",
      "explore.c3Title": "下载与快速开始",
      "explore.c3Body":
        "获取 Windows / macOS / Linux 安装包、源码编译命令、CLI 参数说明及初始化 config.json 示例。",
      "explore.c3Cta": "前往下载 →",
      "arch.title": "单实例进程内架构",
      "arch.lead":
        "CLI 服务与 Wails v3 桌面外壳共用同一 Go 核心 (pkg/app)，实时热重载模型提供方、移动端监听与检索索引。",
      "arch.s1Title": "Room & Context",
      "arch.s1Desc": "装配用户人设、角色快照、共享价值观与召回的长期记忆上下文。",
      "arch.s2Title": "Tool & Approval",
      "arch.s2Desc": "由 Decisions 风险判断决定是否弹出工具审批或向用户发起确认提问。",
      "arch.s3Title": "State & Outbox",
      "arch.s3Desc": "RDB 事务提交后，由 Outbox 后台工作器异步更新搜索索引与角色价值观。",
      "arch.s4Title": "Desktop & Mobile Web",
      "arch.s4Desc": "开机最小化驻留系统托盘，并按配置的 IP 与端口提供仅限 Rooms 的移动网页服务。",
      "arch.g1": "二进制与模块",
      "arch.g2": "存储后端",
      "arch.g3": "前端技术栈",
      "archPage.badge": "Q v2 系统架构",
      "archPage.docsBtn": "查看 GitHub ADR 与规范",
      "archPage.flowTitle": "回合执行与数据流",
      "archPage.flowLead":
        "从上下文装配、Decisions 风险审批到 RDB 事务提交及 Outbox 异步索引的四阶段流水线。",
      "archPage.deepTitle": "核心子系统设计边界",
      "archPage.deepLead":
        "存储权威性、记忆作用域、工具审批门控及 ACP 子进程运行边界的设计说明。",
      "archPage.d1Title": "权威 RDB + Outbox 异步索引",
      "archPage.d1Body":
        "所有对话消息、工具审批与沉淀价值观首先在 SQLite / PostgreSQL / MySQL 事务中原子提交，再由 Outbox 后台工作器异步刷新 Bleve+HNSW 或 OpenSearch 索引。",
      "archPage.d2Title": "角色价值观与房间情绪隔离 + 前缀缓存",
      "archPage.d2Body":
        "价值观 (Values) 按角色 ID 跨房间共享合并，自我情绪与关系信任则按房间独立演化，并结合只增不改的系统前缀与手动 Compact 摘要保持缓存命中率。",
      "archPage.d3Title": "Decisions 审批门控与移动端安全边界",
      "archPage.d3Body":
        "在 auto-detection 模式下，敏感工具调用需先通过 Decisions 风险评估才请求用户确认；移动端监听器 (17071) 仅暴露 Rooms 界面与接口，隔离管理端配置路由。",
      "archPage.d4Title": "ACP v1 Stdio 客户端与会话复用",
      "archPage.d4Body":
        "pkg/llm/providers/acp 零外部依赖驱动 AGY / Codex / Grok 等 stdio JSON-RPC 智能体，以 tool_calling: false 避免工具循环冲突，并通过 LRU 会话缓存无缝续接多轮对话。",
      "dl.title": "下载与快速开始",
      "dl.lead":
        "从 GitHub Releases 获取各平台安装程序与便携压缩包，或直接从 v2 分支源码编译。",
      "dl.winDesc": "提供 NSIS 安装程序（支持托盘与开机自启）及便携版 ZIP 压缩包",
      "dl.macDesc": "提供 Apple Silicon (arm64) 桌面端 DMG 镜像及 tar.gz 压缩包",
      "dl.linuxDesc": "提供 amd64 平台 DEB/RPM 安装包（GTK4/WebKitGTK）及 tar.gz 压缩包",
      "dl.button": "查看最新发布",
      "dl.code1Title": "从源码构建并运行",
      "dl.code2Title": "移动端托管与开机自启 (~/.q/config.json)",
      "dlPage.badge": "Q v2 发行版与源码编译",
      "dlPage.osTitle": "全平台发行包",
      "dlPage.osLead": "生产构建的 React Studio 界面已内嵌于可执行文件中，开箱即用。",
      "dlPage.cliTitle": "启动参数与初始化说明",
      "dlPage.cliLead": "可通过 CLI 参数隔离数据目录或更改端口；启动后在 Settings → Providers 一键添加 ACP 预设。",
      "dlPage.thFlag": "参数 / 路径",
      "dlPage.thDefault": "默认值",
      "dlPage.thDesc": "说明",
      "dlPage.r1Desc": "指定 config.json、数据库与本地 Blob 的存储目录。",
      "dlPage.r2Desc": "指定 Q Studio 网页端与 HTTP API 的监听地址和端口。",
      "dlPage.r3Desc": "桌面端启动后直接最小化驻留系统托盘，不主动弹出主窗口。",
      "footer.note": "Q v2 — 本地优先的角色对话与自主工具工作室",
      "footer.releases": "Releases",
      "footer.specs": "设计文档",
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
  const pageId = document.documentElement.getAttribute("data-page") || "home";

  const applyLanguage = (lang) => {
    currentLang = dict[lang] ? lang : "ko";
    const strings = dict[currentLang];
    document.documentElement.lang = htmlLangMap[currentLang] || "ko";
    if (pageTitles[pageId]?.[currentLang]) {
      document.title = pageTitles[pageId][currentLang];
    }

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
    if (langSelect) {
      langSelect.value = currentLang;
    }

    try {
      localStorage.setItem("q-site-lang", currentLang);
    } catch {}
  };

  // Theme management matching web/src/components/theme-switcher.tsx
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

  // Hero preview tabs
  const previewTabs = document.querySelectorAll("[data-preview-tab]");
  const desktopPane = document.getElementById("preview-desktop");
  const mobilePane = document.getElementById("preview-mobile");
  previewTabs.forEach((btn) => {
    btn.addEventListener("click", () => {
      const target = btn.getAttribute("data-preview-tab");
      previewTabs.forEach((tab) => {
        tab.setAttribute("aria-selected", tab === btn ? "true" : "false");
      });
      if (desktopPane) desktopPane.hidden = target !== "desktop";
      if (mobilePane) mobilePane.hidden = target !== "mobile";
    });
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

  applyTheme(currentTheme);
  applyLanguage(currentLang);
})();
