(() => {
  const htmlLangMap = {
    ko: "ko",
    en: "en",
    ja: "ja",
    "zh-cn": "zh-CN",
  };

  const pageTitles = {
    home: {
      ko: "Q v2 — 로컬 캐릭터 채팅",
      en: "Q v2 — Local AI character chat",
      ja: "Q v2 — ローカルキャラクターチャット",
      "zh-cn": "Q v2 — 本地 AI 角色聊天",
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
      "hero.badge": "로컬 우선 · 데스크톱과 모바일 웹",
      "hero.title": "캐릭터 대화와 작업을 한 방에서",
      "hero.lead": "Q v2는 내 컴퓨터에서 실행되는 캐릭터 채팅 앱입니다. 모델을 연결해 1:1이나 그룹으로 대화하고, 이전 대화의 기억을 이어가며, 승인 정책에 따라 도구를 사용할 수 있습니다.",
      "hero.ctaDownload": "다운로드 · 빠른 시작",
      "hero.ctaGuide": "사용 가이드",
      "hero.ctaSource": "GitHub (v2 브랜치)",
      "hero.chip1": "Go 코어 + Wails v3 데스크톱",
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
      "features.title": "Q로 할 수 있는 일",
      "features.lead":
        "캐릭터와 대화하고, 필요한 경우 같은 룸에서 도구를 사용해 작업을 이어갈 수 있습니다.",
      "features.f1Title": "1:1과 그룹 대화",
      "features.f1Body":
        "캐릭터 한 명과 대화하거나 여러 캐릭터를 같은 룸에 초대할 수 있습니다. 응답 도중 끼어들거나 생성을 멈출 수도 있습니다.",
      "features.f2Title": "캐릭터의 가치관과 장기 기억",
      "features.f2Body":
        "캐릭터는 이전 대화의 기억을 활용할 수 있습니다. 가치관은 같은 캐릭터를 쓰는 룸에 공유되고, 감정과 관계 상태는 룸마다 따로 쌓입니다.",
      "features.f3Title": "도구와 승인 정책",
      "features.f3Body":
        "파일, 셸, 브라우저, 지식 아카이브 등 Q의 도구를 대화 중에 사용할 수 있습니다. 룸이나 캐릭터 설정에서 사용자 승인을 요청할 조건을 정합니다.",
      "features.f4Title": "데스크톱과 모바일 웹",
      "features.f4Body":
        "데스크톱 앱을 시스템 트레이에서 실행할 수 있습니다. 모바일 웹을 켜면 신뢰하는 네트워크의 휴대폰 브라우저에서 룸을 열 수 있습니다.",
      "features.f5Title": "조합 가능한 스토리지",
      "features.f5Body":
        "RDB(SQLite · PostgreSQL · MySQL), 검색(Bleve + HNSW · OpenSearch), Blob(Local · S3)을 자유롭게 조합하고 아웃박스 기반으로 동기화합니다.",
      "features.f6Title": "ACP 에이전트 연결",
      "features.f6Body":
        "Codex, Antigravity, Grok 같은 ACP 에이전트를 모델 제공자로 등록할 수 있습니다. 등록한 에이전트의 모델을 캐릭터나 룸에서 선택하세요.",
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
      "arch.lead": "CLI 서버와 Wails v3 데스크톱 앱은 같은 Go 코어(pkg/app)를 사용합니다. 대화와 턴 상태는 관계형 DB에 저장되고, 검색 인덱스는 백그라운드에서 갱신됩니다.",
      "arch.s1Title": "Room & Context",
      "arch.s1Desc": "페르소나, 캐릭터 스냅샷, 공유 가치관과 기억 회상 컨텍스트를 조합합니다.",
      "arch.s2Title": "Tool & Approval",
      "arch.s2Desc": "내장 도구는 설정된 승인 정책을 따릅니다. 자동 감지 모드에서는 Decisions가 승인 필요 여부를 판단합니다.",
      "arch.s3Title": "State & Outbox",
      "arch.s3Desc": "대화 기록과 검색 갱신 내역을 DB에 저장합니다. Outbox 워커는 검색 인덱스를 갱신합니다.",
      "arch.s4Title": "응답 스트리밍과 후속 처리",
      "arch.s4Desc": "웹 UI는 SSE로 응답과 도구 상태를 받습니다. 확정된 턴의 기억과 캐릭터 상태는 백그라운드에서 갱신됩니다.",
      "arch.g1": "바이너리 & 패키지",
      "arch.g2": "스토리지 백엔드",
      "arch.g3": "프론트엔드 스택",
      "archPage.badge": "Q v2 시스템 설계",
      "archPage.docsBtn": "GitHub ADR · 스펙 보기",
      "archPage.flowTitle": "턴 실행 및 데이터 흐름",
      "archPage.flowLead": "사용자 입력으로부터 컨텍스트를 조립하고 도구를 실행한 뒤, 응답을 저장하고 검색에 반영합니다.",
      "archPage.deepTitle": "핵심 서브시스템 설계",
      "archPage.deepLead":
        "ADR과 스펙에 정의된 데이터 권위, 기억 범위, 도구 게이트, ACP 연동 경계입니다.",
      "archPage.d1Title": "관계형 DB와 검색 인덱스",
      "archPage.d1Body": "대화와 턴의 원본은 SQLite, PostgreSQL, MySQL 중 하나에 저장합니다. Bleve + HNSW 또는 OpenSearch는 검색용 인덱스를 유지하므로, 새 기록이 검색에 반영되기까지 시간이 걸릴 수 있습니다.",
      "archPage.d2Title": "캐릭터 가치관 · 룸 감정 분리 & 프리픽스 캐시",
      "archPage.d2Body":
        "가치관(Values)은 캐릭터 ID 기준으로 룸 간 공유·리베이스(Rebase)되고, Self Affect와 관계 신뢰도는 룸 단위로 유지됩니다. 시스템 프리픽스와 수동 Compact 요약을 분리해 프롬프트 캐시 적중률을 지킵니다.",
      "archPage.d3Title": "내장 도구 승인과 모바일 웹",
      "archPage.d3Body": "Q의 내장 도구는 승인 설정에 따라 동작합니다. 선택적으로 켜는 모바일 웹은 Rooms 기능을 제공하며 설정·캐릭터 편집 화면은 차단합니다. 모바일 접속에는 신뢰하는 네트워크를 사용합니다.",
      "archPage.d4Title": "ACP v1 Stdio 클라이언트 & 세션 재사용",
      "archPage.d4Body": "Q는 ACP v1 에이전트를 로컬 프로세스로 시작하고 표준 입출력으로 연결합니다. 에이전트가 자체 도구를 실행하며, 작업 경로와 대화 문맥이 호환되면 Q가 기존 ACP 세션을 재사용합니다.",
      "dl.title": "다운로드 및 빠른 시작",
      "dl.lead": "운영체제에 맞는 설치 파일을 받고 Q를 실행하세요. 데스크톱 앱과 CLI 서버 중 사용 방식에 맞는 쪽을 선택할 수 있습니다.",
      "dl.winDesc": "NSIS 설치 프로그램(트레이 · 로그인 자동 실행 지원) 및 포터블 ZIP 제공",
      "dl.macDesc": "Apple Silicon(arm64) 데스크톱 DMG 앱 번들 및 포터블 tar.gz 제공",
      "dl.linuxDesc": "amd64용 DEB/RPM 패키지(GTK4/WebKitGTK) 및 포터블 tar.gz 제공",
      "dl.button": "최신 릴리스 보기",
      "dl.code1Title": "소스에서 빌드",
      "dl.code2Title": "CLI 서버 실행",
      "dlPage.badge": "Q v2 릴리스 & 소스 빌드",
      "dlPage.osTitle": "OS별 릴리스 패키지",
      "dlPage.osLead": "지원 플랫폼과 파일 목록은 GitHub 릴리스의 Assets에서 확인할 수 있습니다. 데스크톱 앱은 운영체제의 웹뷰를 사용합니다.",
      "dlPage.cliTitle": "CLI 실행과 데이터 경로",
      "dlPage.cliLead": "압축을 푼 디렉터리에서 macOS·Linux는 ./q serve, Windows PowerShell은 .\\q.exe serve를 실행하세요. 브라우저에서 http://127.0.0.1:17070을 열면 됩니다.",
      "dlPage.thFlag": "플래그 / 경로",
      "dlPage.thDefault": "기본값",
      "dlPage.thDesc": "설명",
      "dlPage.r1Desc": "-data-dir, Q_DATA_DIR 환경 변수, ~/.q 순서로 데이터 경로를 선택합니다.",
      "dlPage.r2Desc": "Q 스튜디오 웹 UI와 HTTP API 리스닝 주소를 지정합니다.",
      "dlPage.r3Desc": "q-desktop을 창 없이 시스템 트레이에서 시작합니다.",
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
      "hero.badge": "Local-first desktop app and mobile web",
      "hero.title": "Chat and work with AI characters",
      "hero.lead": "Q v2 runs on your computer. Connect a model, chat one-on-one or in a group, and pick up where you left off. Approval settings govern how Q uses tools during the conversation.",
      "hero.ctaDownload": "Download & Quick Start",
      "hero.ctaGuide": "User guide",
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
      "features.title": "What you can do with Q",
      "features.lead":
        "Chat with characters and use tools in the same room when you need to get work done.",
      "features.f1Title": "Direct and group chats",
      "features.f1Body":
        "Chat with one character or invite several into a room. You can interject or stop a response in progress.",
      "features.f2Title": "Character values and long-term memory",
      "features.f2Body":
        "Characters can draw on memories from earlier conversations. They share values across rooms while their emotional and relationship states develop in each room.",
      "features.f3Title": "Tools and approvals",
      "features.f3Body":
        "Use Q’s file, shell, browser, and knowledge archive tools during a conversation. Set when Q asks for approval in room or character settings.",
      "features.f4Title": "Desktop and mobile web",
      "features.f4Body":
        "Keep the desktop app in the system tray. Enable mobile web to open rooms from a phone browser on a trusted network.",
      "features.f5Title": "Composable Storage",
      "features.f5Body":
        "Mix and match SQLite, PostgreSQL, or MySQL for authority, Bleve+HNSW or OpenSearch for recall/search, and local or S3 blob storage with transactional outbox sync.",
      "features.f6Title": "Connect ACP agents",
      "features.f6Body":
        "Add ACP agents such as Codex, Antigravity, and Grok as model providers. Select one of their models for a character or room.",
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
      "arch.lead": "The CLI server and Wails v3 desktop app share the Go core in pkg/app. A relational database stores conversations and turn state. A background worker updates the search index.",
      "arch.s1Title": "Room & Context",
      "arch.s1Desc": "Assembles persona, character snapshots, shared values, and recalled memories.",
      "arch.s2Title": "Tool & Approval",
      "arch.s2Desc": "Built-in tools follow the configured approval policy. In auto-detection mode, Decisions evaluates whether to ask for approval.",
      "arch.s3Title": "State & Outbox",
      "arch.s3Desc": "Q stores the conversation and queues index updates in the database. The Outbox worker applies those updates to the search index.",
      "arch.s4Title": "Streaming and follow-up",
      "arch.s4Desc": "The web UI receives replies and tool status over SSE. Background jobs update memory and character state after a turn is committed.",
      "arch.g1": "Binaries & Packages",
      "arch.g2": "Storage Backends",
      "arch.g3": "Frontend Stack",
      "archPage.badge": "Q v2 System Design",
      "archPage.docsBtn": "View GitHub ADRs & Specs",
      "archPage.flowTitle": "Turn Execution & Data Flow",
      "archPage.flowLead": "Q builds context for the incoming message, runs tools as needed, saves the reply, and updates search in the background.",
      "archPage.deepTitle": "Core Subsystem Boundaries",
      "archPage.deepLead":
        "How storage authority, persona memory scoping, tool approvals, and ACP subprocesses fit together.",
      "archPage.d1Title": "Relational storage and search indexing",
      "archPage.d1Body": "SQLite, PostgreSQL, or MySQL holds the source records for conversations and turns. Bleve + HNSW or OpenSearch maintains a separate search index, so new records can take time to appear in search.",
      "archPage.d2Title": "Character Values vs. Room Affect & Prefix Caching",
      "archPage.d2Body":
        "Values are shared and rebased by character ID across rooms, while Self Affect and relationship trust remain per-room alongside append-only prompt prefixes and manual compaction summaries.",
      "archPage.d3Title": "Built-in tool approvals and mobile web",
      "archPage.d3Body": "Q’s built-in tools follow its approval settings. The optional mobile listener serves Rooms features and blocks settings and character editing. Use a trusted network for mobile access.",
      "archPage.d4Title": "ACP v1 Stdio Client & Session Reuse",
      "archPage.d4Body": "Q starts ACP v1 agents as local processes and connects over standard input and output. Each agent runs its own tools. Q can reuse its session when the working directory and conversation history still match.",
      "dl.title": "Download & Quick Start",
      "dl.lead": "Download the package for your operating system. Choose the desktop app for a native window or the CLI server to use Q from a browser.",
      "dl.winDesc": "Includes NSIS setup installer (with tray & autostart) and portable ZIP archives.",
      "dl.macDesc": "Provides Apple Silicon (arm64) DMG app bundle and portable tar.gz archive.",
      "dl.linuxDesc": "Provides amd64 DEB/RPM packages (GTK4/WebKitGTK) and portable tar.gz archive.",
      "dl.button": "View Latest Release",
      "dl.code1Title": "Build from source",
      "dl.code2Title": "Start the CLI server",
      "dlPage.badge": "Q v2 Releases & Source Build",
      "dlPage.osTitle": "OS Release Packages",
      "dlPage.osLead": "See Assets on GitHub Releases for the packages available for each platform. The desktop app uses your system webview.",
      "dlPage.cliTitle": "Run Q from the command line",
      "dlPage.cliLead": "From the extracted directory, run ./q serve on macOS or Linux, or .\\q.exe serve in Windows PowerShell. Then open http://127.0.0.1:17070 in your browser.",
      "dlPage.thFlag": "Flag / Path",
      "dlPage.thDefault": "Default",
      "dlPage.thDesc": "Description",
      "dlPage.r1Desc": "The data directory comes from -data-dir, then Q_DATA_DIR, then ~/.q.",
      "dlPage.r2Desc": "HTTP listen host and port for Q Studio and local REST/SSE APIs.",
      "dlPage.r3Desc": "Starts q-desktop in the system tray with its window hidden.",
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
      "hero.badge": "ローカルで動くデスクトップアプリとモバイル Web",
      "hero.title": "キャラクターと話し、同じルームで作業する",
      "hero.lead": "Q v2 は自分のコンピューターで動くキャラクターチャットアプリです。モデルを接続して 1 対 1 やグループで会話し、過去のやり取りを踏まえながら、承認ポリシーに沿ってツールを使えます。",
      "hero.ctaDownload": "ダウンロード & クイックスタート",
      "hero.ctaGuide": "ユーザーガイド",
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
      "features.title": "Q でできること",
      "features.lead":
        "キャラクターと会話し、必要に応じて同じルームでツールを使って作業できます。",
      "features.f1Title": "1 対 1 とグループの会話",
      "features.f1Body":
        "キャラクターとの 1 対 1 の会話や、複数のキャラクターが参加するルームを作れます。応答中の割り込みや停止もできます。",
      "features.f2Title": "キャラクターの価値観と長期記憶",
      "features.f2Body":
        "キャラクターは過去の会話の記憶を活用できます。価値観は同じキャラクターを使うルーム間で共有され、感情や関係性はルームごとに変化します。",
      "features.f3Title": "ツールと承認ポリシー",
      "features.f3Body":
        "会話の途中でファイル、シェル、ブラウザー、知識アーカイブなどのツールを使えます。承認を求める条件はルームやキャラクターの設定で指定できます。",
      "features.f4Title": "デスクトップとモバイル Web",
      "features.f4Body":
        "デスクトップアプリをシステムトレイに常駐できます。モバイル Web を有効にすると、信頼できるネットワーク内のスマートフォンからルームを開けます。",
      "features.f5Title": "組み合わせ可能なストレージ",
      "features.f5Body":
        "権威 RDB (SQLite · PostgreSQL · MySQL)、検索 (Bleve + HNSW · OpenSearch)、Blob (Local · S3) を柔軟に構成し Outbox で非同期同期します。",
      "features.f6Title": "ACP エージェントとの連携",
      "features.f6Body":
        "Codex、Antigravity、Grok などの ACP エージェントをモデル提供元として登録できます。登録したモデルをキャラクターやルームで選択します。",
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
      "arch.lead": "CLI サーバーと Wails v3 デスクトップアプリは pkg/app の Go コアを共有します。会話とターンの状態はリレーショナルデータベースに保存し、検索インデックスはバックグラウンドで更新します。",
      "arch.s1Title": "Room & Context",
      "arch.s1Desc": "ペルソナ、キャラクタースナップショット、共有価値観と想起記憶を組み立てます。",
      "arch.s2Title": "Tool & Approval",
      "arch.s2Desc": "組み込みツールは設定された承認ポリシーに従います。自動判定モードでは Decisions が承認の要否を判断します。",
      "arch.s3Title": "State & Outbox",
      "arch.s3Desc": "会話の記録とインデックス更新キューをデータベースに保存します。Outbox ワーカーが更新を検索インデックスに反映します。",
      "arch.s4Title": "応答の配信と後処理",
      "arch.s4Desc": "Web UI は SSE で応答とツールの状態を受け取ります。ターンの確定後、記憶とキャラクターの状態をバックグラウンドで更新します。",
      "arch.g1": "バイナリ & パッケージ",
      "arch.g2": "ストレージバックエンド",
      "arch.g3": "フロントエンド",
      "archPage.badge": "Q v2 システム設計",
      "archPage.docsBtn": "GitHub ADR · 仕様を見る",
      "archPage.flowTitle": "ターン実行 & データフロー",
      "archPage.flowLead": "受け取ったメッセージからコンテキストを組み立て、必要に応じてツールを実行し、応答を保存して検索に反映します。",
      "archPage.deepTitle": "主要サブシステムの境界設計",
      "archPage.deepLead":
        "データ権威、記憶スコープ、ツール承認、ACP サブプロセス分離の設計方針です。",
      "archPage.d1Title": "リレーショナルデータベースと検索インデックス",
      "archPage.d1Body": "会話とターンの原本は SQLite、PostgreSQL、MySQL のいずれかに保存します。Bleve + HNSW または OpenSearch の検索インデックスに新しい記録が反映されるまでには時間がかかることがあります。",
      "archPage.d2Title": "キャラクター価値観 vs ルーム感情 & プレフィックスキャッシュ",
      "archPage.d2Body":
        "価値観 (Values) はキャラクター ID 単位でルーム横断に共有・リベースされ、感情と信頼度はルーム単位で保持しつつ追記型プレフィックスキャッシュを維持します。",
      "archPage.d3Title": "組み込みツールの承認とモバイル Web",
      "archPage.d3Body": "Q の組み込みツールは承認設定に従います。オプションのモバイル Web は Rooms の機能を提供し、設定やキャラクター編集へのアクセスは遮断します。信頼できるネットワークで利用してください。",
      "archPage.d4Title": "ACP v1 Stdio クライアント & セッション再利用",
      "archPage.d4Body": "Q は ACP v1 エージェントをローカルプロセスとして起動し、標準入出力で接続します。ツールはエージェントが実行し、作業ディレクトリと会話履歴が一致する場合は既存セッションを再利用できます。",
      "dl.title": "ダウンロード & クイックスタート",
      "dl.lead": "OS に合ったパッケージを取得してください。専用ウィンドウで使うならデスクトップアプリ、ブラウザーで使うなら CLI サーバーを選べます。",
      "dl.winDesc": "NSIS インストーラー（トレイ・自動起動対応）およびポータブル ZIP を提供",
      "dl.macDesc": "Apple Silicon (arm64) 向け DMG アプリバンドルおよび tar.gz を提供",
      "dl.linuxDesc": "amd64 向け DEB/RPM パッケージ (GTK4/WebKitGTK) と tar.gz を提供",
      "dl.button": "最新リリースを見る",
      "dl.code1Title": "ソースからビルド",
      "dl.code2Title": "CLI サーバーを起動",
      "dlPage.badge": "Q v2 リリース & ソースビルド",
      "dlPage.osTitle": "OS 別リリース一覧",
      "dlPage.osLead": "配布ファイルと対応プラットフォームは GitHub Releases の Assets で確認できます。デスクトップアプリは OS の WebView を使用します。",
      "dlPage.cliTitle": "コマンドラインで Q を起動",
      "dlPage.cliLead": "展開先で macOS・Linux は ./q serve、Windows PowerShell は .\\q.exe serve を実行します。ブラウザーで http://127.0.0.1:17070 を開いてください。",
      "dlPage.thFlag": "フラグ / パス",
      "dlPage.thDefault": "既定値",
      "dlPage.thDesc": "説明",
      "dlPage.r1Desc": "データの保存先は -data-dir、環境変数 Q_DATA_DIR、~/.q の順に選ばれます。",
      "dlPage.r2Desc": "Q Studio Web UI と HTTP API の待受アドレスを指定します。",
      "dlPage.r3Desc": "q-desktop のウィンドウを表示せずにシステムトレイで起動します。",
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
      "hero.badge": "本地优先 · 桌面应用与移动网页",
      "hero.title": "和 AI 角色在同一个房间聊天、做事",
      "hero.lead": "Q v2 是运行在你电脑上的角色聊天应用。连接模型后，可以进行一对一或多人对话，延续之前的记忆，并按审批策略使用工具。",
      "hero.ctaDownload": "下载与快速开始",
      "hero.ctaGuide": "使用指南",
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
      "features.title": "你可以用 Q 做什么",
      "features.lead":
        "与角色聊天，需要时也可在同一个房间使用工具完成工作。",
      "features.f1Title": "单聊与群聊",
      "features.f1Body":
        "可以与单个角色聊天，也可以邀请多个角色进入同一个房间。回复生成时可以插话或停止。",
      "features.f2Title": "角色价值观与长期记忆",
      "features.f2Body":
        "角色可以使用以往对话的记忆。价值观在使用同一角色的房间之间共享，情绪和关系状态则在各房间分别积累。",
      "features.f3Title": "工具与审批策略",
      "features.f3Body":
        "对话中可使用文件、终端、浏览器和知识归档等 Q 工具。可在房间或角色设置中指定何时请求用户审批。",
      "features.f4Title": "桌面端与移动网页",
      "features.f4Body":
        "桌面应用可在系统托盘中运行。启用移动网页后，可以在受信网络中通过手机浏览器打开房间。",
      "features.f5Title": "可组合存储后端",
      "features.f5Body":
        "自由组合 SQLite / PostgreSQL / MySQL 权威库、Bleve+HNSW / OpenSearch 检索引擎以及本地 / S3 对象存储，通过 Outbox 异步同步。",
      "features.f6Title": "连接 ACP 代理",
      "features.f6Body":
        "可以将 Codex、Antigravity、Grok 等 ACP 代理添加为模型提供方，然后在角色或房间中选择其模型。",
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
      "arch.lead": "CLI 服务和 Wails v3 桌面应用共用 pkg/app 中的 Go 核心。对话和轮次状态保存在关系型数据库中，搜索索引在后台更新。",
      "arch.s1Title": "Room & Context",
      "arch.s1Desc": "装配用户人设、角色快照、共享价值观与召回的长期记忆上下文。",
      "arch.s2Title": "Tool & Approval",
      "arch.s2Desc": "内置工具遵循配置的审批策略。在自动检测模式下，Decisions 判断是否需要请求批准。",
      "arch.s3Title": "State & Outbox",
      "arch.s3Desc": "Q 在数据库中保存对话并登记索引更新。Outbox 工作进程随后把更新应用到搜索索引。",
      "arch.s4Title": "流式回复与后续处理",
      "arch.s4Desc": "网页界面通过 SSE 接收回复和工具状态。轮次提交后，后台任务更新记忆与角色状态。",
      "arch.g1": "二进制与模块",
      "arch.g2": "存储后端",
      "arch.g3": "前端技术栈",
      "archPage.badge": "Q v2 系统架构",
      "archPage.docsBtn": "查看 GitHub ADR 与规范",
      "archPage.flowTitle": "回合执行与数据流",
      "archPage.flowLead": "Q 根据收到的消息组装上下文，按需调用工具，保存回复并在后台更新搜索索引。",
      "archPage.deepTitle": "核心子系统设计边界",
      "archPage.deepLead":
        "存储权威性、记忆作用域、工具审批门控及 ACP 子进程运行边界的设计说明。",
      "archPage.d1Title": "关系型数据库与搜索索引",
      "archPage.d1Body": "SQLite、PostgreSQL 或 MySQL 保存对话和轮次的原始记录。Bleve + HNSW 或 OpenSearch 维护独立的搜索索引，新记录可能需要一段时间才会出现在搜索结果中。",
      "archPage.d2Title": "角色价值观与房间情绪隔离 + 前缀缓存",
      "archPage.d2Body":
        "价值观 (Values) 按角色 ID 跨房间共享合并，自我情绪与关系信任则按房间独立演化，并结合只增不改的系统前缀与手动 Compact 摘要保持缓存命中率。",
      "archPage.d3Title": "内置工具审批与移动网页",
      "archPage.d3Body": "Q 的内置工具遵循审批设置。可选的移动网页服务提供 Rooms 功能，并阻止访问设置和角色编辑。请在可信网络上使用移动访问。",
      "archPage.d4Title": "ACP v1 Stdio 客户端与会话复用",
      "archPage.d4Body": "Q 将 ACP v1 代理作为本地进程启动，通过标准输入输出连接。代理运行自己的工具，工作目录和对话历史匹配时，Q 可以复用现有会话。",
      "dl.title": "下载与快速开始",
      "dl.lead": "下载适合你操作系统的软件包。要使用独立窗口，请选桌面应用；要在浏览器中使用，请选 CLI 服务。",
      "dl.winDesc": "提供 NSIS 安装程序（支持托盘与开机自启）及便携版 ZIP 压缩包",
      "dl.macDesc": "提供 Apple Silicon (arm64) 桌面端 DMG 镜像及 tar.gz 压缩包",
      "dl.linuxDesc": "提供 amd64 平台 DEB/RPM 安装包（GTK4/WebKitGTK）及 tar.gz 压缩包",
      "dl.button": "查看最新发布",
      "dl.code1Title": "从源码构建",
      "dl.code2Title": "启动 CLI 服务",
      "dlPage.badge": "Q v2 发行版与源码编译",
      "dlPage.osTitle": "全平台发行包",
      "dlPage.osLead": "请在 GitHub Releases 的 Assets 中查看各平台可用的软件包。桌面应用使用操作系统的 WebView。",
      "dlPage.cliTitle": "从命令行运行 Q",
      "dlPage.cliLead": "在解压目录中，macOS 或 Linux 使用 ./q serve，Windows PowerShell 使用 .\\q.exe serve。然后在浏览器中打开 http://127.0.0.1:17070。",
      "dlPage.thFlag": "参数 / 路径",
      "dlPage.thDefault": "默认值",
      "dlPage.thDesc": "说明",
      "dlPage.r1Desc": "按 -data-dir、Q_DATA_DIR 环境变量、~/.q 的顺序选择数据目录。",
      "dlPage.r2Desc": "指定 Q Studio 网页端与 HTTP API 的监听地址和端口。",
      "dlPage.r3Desc": "启动 q-desktop 时隐藏窗口，并在系统托盘中运行。",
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
