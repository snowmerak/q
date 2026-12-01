(() => {
  const htmlLangMap = {
    ko: "ko",
    en: "en",
    ja: "ja",
    "zh-cn": "zh-CN",
  };

  const dict = {
    ko: {
      "nav.aria": "주요 탐색",
      "nav.features": "주요 기능",
      "nav.architecture": "아키텍처",
      "nav.download": "다운로드",
      "nav.docs": "가이드",
      "controls.langAria": "언어 선택",
      "controls.themeAria": "테마 전환",
      "controls.copy": "복사",
      "controls.copied": "복사됨",
      "hero.badge": "로컬 우선 · 데스크탑 & 내장 모바일 웹",
      "hero.title": "캐릭터 대화로 이어지는 자율 작업 스튜디오",
      "hero.lead":
        "Q v2는 1:1·멀티캐릭터 채팅 룸의 자연스러운 대화 경험 위에 장기 기억, 공유 가치관, 승인 게이트 기반 내장 도구, 데스크탑 트레이 자동 실행과 모바일 전용 웹 호스팅을 하나로 결합합니다.",
      "hero.ctaDownload": "릴리스 다운로드",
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
        "단순한 챗봇 UI가 아니라, 영속 기억과 가치관을 유지한 채 실제 파일·셸·브라우저·MCP 도구를 다루는 통합 런타임입니다.",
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
      "dl.title": "다운로드 및 빠른 시작",
      "dl.lead":
        "GitHub Releases에서 OS별 데스크탑 설치 파일과 포터블 바이너리 묶음을 받거나, 소스에서 바로 빌드할 수 있습니다.",
      "dl.winDesc": "NSIS 설치 프로그램(트레이 · 로그인 자동 실행 지원) 및 포터블 ZIP 제공",
      "dl.macDesc": "Apple Silicon(arm64) 데스크탑 DMG 앱 번들 및 포터블 tar.gz 제공",
      "dl.linuxDesc": "amd64용 DEB/RPM 패키지(GTK4/WebKitGTK) 및 포터블 tar.gz 제공",
      "dl.button": "최신 릴리스 보기",
      "dl.code1Title": "소스 빌드 및 실행",
      "dl.code2Title": "모바일 웹 호스팅 & 부팅 자동 시작 (~/.q/config.json)",
      "footer.note": "Q v2 — 로컬 우선 캐릭터 대화 & 자율 도구 스튜디오",
      "footer.releases": "Releases",
      "footer.docs": "가이드",
      "footer.specs": "설계 문서",
    },
    en: {
      "nav.aria": "Primary navigation",
      "nav.features": "Features",
      "nav.architecture": "Architecture",
      "nav.download": "Download",
      "nav.docs": "Guide",
      "controls.langAria": "Select language",
      "controls.themeAria": "Switch theme",
      "controls.copy": "Copy",
      "controls.copied": "Copied",
      "hero.badge": "Local-First · Desktop & Built-In Mobile Web",
      "hero.title": "A Character-Chat-First AI Studio Built for Real Work",
      "hero.lead":
        "Q v2 combines 1:1 and multi-actor chat rooms with persistent memories, character-scoped values, approval-gated tools, boot-ready desktop tray hosting, and a dedicated Rooms-only mobile web endpoint.",
      "hero.ctaDownload": "Download Release",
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
        "More than a chat wrapper: Q keeps memories, affect, and values coherent across turns while operating files, shells, browsers, and MCP servers safely.",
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
      "dl.title": "Download & Quick Start",
      "dl.lead":
        "Grab OS installers or portable archives from GitHub Releases, or build directly from the v2 branch.",
      "dl.winDesc": "Includes NSIS setup installer (with tray & autostart) and portable ZIP archives.",
      "dl.macDesc": "Provides Apple Silicon (arm64) DMG app bundle and portable tar.gz archive.",
      "dl.linuxDesc": "Provides amd64 DEB/RPM packages (GTK4/WebKitGTK) and portable tar.gz archive.",
      "dl.button": "View Latest Release",
      "dl.code1Title": "Build & Run from Source",
      "dl.code2Title": "Mobile Hosting & Boot Autostart (~/.q/config.json)",
      "footer.note": "Q v2 — Local-first character chat & autonomous tool studio",
      "footer.releases": "Releases",
      "footer.docs": "Guide",
      "footer.specs": "Specs",
    },
    ja: {
      "nav.aria": "メインナビゲーション",
      "nav.features": "主な機能",
      "nav.architecture": "アーキテクチャ",
      "nav.download": "ダウンロード",
      "nav.docs": "ガイド",
      "controls.langAria": "言語を選択",
      "controls.themeAria": "テーマを切り替え",
      "controls.copy": "コピー",
      "controls.copied": "コピー済み",
      "hero.badge": "ローカルファースト · デスクトップ & 内蔵モバイルWeb",
      "hero.title": "キャラクター対話で進める自律作業スタジオ",
      "hero.lead":
        "Q v2 は 1対1・マルチキャラクタールームの自然な会話体験に、長期記憶・共有価値観・承認ゲート付き内蔵ツール・起動時トレイ常駐とモバイル専用Webホスティングを統合した AI プラットフォームです。",
      "hero.ctaDownload": "リリースをダウンロード",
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
        "単なるチャット UI ではなく、長期記憶や感情・価値観を保ちながら実際のファイル・シェル・ブラウザ・MCP ツールを安全に操作します。",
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
      "dl.title": "ダウンロード & クイックスタート",
      "dl.lead":
        "GitHub Releases から各 OS 向けインストーラーやポータブルアーカイブを取得するか、v2 ブランチから直接ビルドできます。",
      "dl.winDesc": "NSIS インストーラー（トレイ・自動起動対応）およびポータブル ZIP を提供",
      "dl.macDesc": "Apple Silicon (arm64) 向け DMG アプリバンドルおよび tar.gz を提供",
      "dl.linuxDesc": "amd64 向け DEB/RPM パッケージ (GTK4/WebKitGTK) と tar.gz を提供",
      "dl.button": "最新リリースを見る",
      "dl.code1Title": "ソースからのビルド & 実行",
      "dl.code2Title": "モバイルWeb配信 & 自動起動 (~/.q/config.json)",
      "footer.note": "Q v2 — ローカルファーストなキャラクター対話 & 自律ツールスタジオ",
      "footer.releases": "Releases",
      "footer.docs": "ガイド",
      "footer.specs": "設計ドキュメント",
    },
    "zh-cn": {
      "nav.aria": "主导航",
      "nav.features": "核心功能",
      "nav.architecture": "架构设计",
      "nav.download": "下载安装",
      "nav.docs": "使用指南",
      "controls.langAria": "选择语言",
      "controls.themeAria": "切换主题",
      "controls.copy": "复制",
      "controls.copied": "已复制",
      "hero.badge": "本地优先 · 桌面端与内置移动端网页",
      "hero.title": "以角色对话为核心的自主任务工作室",
      "hero.lead":
        "Q v2 将一对一与多角色聊天室的自然互动，与长期记忆、角色级共享价值观、审批门控内置工具、桌面托盘开机自启以及移动端专属网页托管融为一体。",
      "hero.ctaDownload": "下载发行版",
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
        "不只是聊天外壳，而是在保持记忆、情绪与价值观连贯的同时，安全操作文件、终端、浏览器和 MCP 工具的集成运行时。",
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
      "dl.title": "下载与快速开始",
      "dl.lead":
        "从 GitHub Releases 获取各平台安装程序与便携压缩包，或直接从 v2 分支源码编译。",
      "dl.winDesc": "提供 NSIS 安装程序（支持托盘与开机自启）及便携版 ZIP 压缩包",
      "dl.macDesc": "提供 Apple Silicon (arm64) 桌面端 DMG 镜像及 tar.gz 压缩包",
      "dl.linuxDesc": "提供 amd64 平台 DEB/RPM 安装包（GTK4/WebKitGTK）及 tar.gz 压缩包",
      "dl.button": "查看最新发布",
      "dl.code1Title": "从源码构建并运行",
      "dl.code2Title": "移动端托管与开机自启 (~/.q/config.json)",
      "footer.note": "Q v2 — 本地优先的角色对话与自主工具工作室",
      "footer.releases": "Releases",
      "footer.docs": "使用指南",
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

  const applyLanguage = (lang) => {
    currentLang = dict[lang] ? lang : "ko";
    const strings = dict[currentLang];
    document.documentElement.lang = htmlLangMap[currentLang] || "ko";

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
