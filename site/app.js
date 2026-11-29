(() => {
  const dict = {
    ko: {
      "nav.aria": "주요 탐색",
      "nav.features": "주요 기능",
      "nav.architecture": "아키텍처",
      "nav.download": "다운로드",
      "nav.docs": "문서",
      "controls.langAria": "언어 전환",
      "controls.themeAria": "테마 전환",
      "controls.copy": "복사",
      "controls.copied": "복사됨",
      "hero.badge": "로컬 우선 · 데스크탑 & 내장 모바일 웹",
      "hero.title": "캐릭터 대화로 이어지는 자율 작업 스튜디오",
      "hero.lead":
        "Q v2는 1:1·멀티캐릭터 채팅 룸의 자연스러운 대화 경험 위에 장기 기억, 공유 가치관, 승인 게이트 기반 내장 도구, 데스크탑 트레이 자동 실행과 모바일 전용 웹 호스팅을 하나로 결합합니다.",
      "hero.ctaDownload": "릴리스 다운로드",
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
      "features.f6Title": "단일 코어 & 독립 CLI",
      "features.f6Body":
        "웹 자산이 임베드된 통합 바이너리 q·q-desktop과 함께, 외부 프로젝트에서도 import하거나 단독 실행할 수 있는 llm-provider·cdp-q-driver CLI를 제공합니다.",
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
      "footer.docs": "문서",
    },
    en: {
      "nav.aria": "Primary navigation",
      "nav.features": "Features",
      "nav.architecture": "Architecture",
      "nav.download": "Download",
      "nav.docs": "Docs",
      "controls.langAria": "Switch language",
      "controls.themeAria": "Switch theme",
      "controls.copy": "Copy",
      "controls.copied": "Copied",
      "hero.badge": "Local-First · Desktop & Built-In Mobile Web",
      "hero.title": "A Character-Chat-First AI Studio Built for Real Work",
      "hero.lead":
        "Q v2 combines 1:1 and multi-actor chat rooms with persistent memories, character-scoped values, approval-gated tools, boot-ready desktop tray hosting, and a dedicated Rooms-only mobile web endpoint.",
      "hero.ctaDownload": "Download Release",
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
      "features.f6Title": "Single Core & Standalone CLIs",
      "features.f6Body":
        "Distributes embedded web binaries q and q-desktop alongside reusable Go packages and standalone llm-provider and cdp-q-driver CLIs.",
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
      "footer.docs": "Docs",
    },
  };

  let currentLang = "ko";
  try {
    const savedLang = localStorage.getItem("q-site-lang");
    if (savedLang === "ko" || savedLang === "en") currentLang = savedLang;
  } catch {}

  const applyLanguage = (lang) => {
    currentLang = dict[lang] ? lang : "ko";
    const strings = dict[currentLang];
    document.documentElement.lang = currentLang;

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

    const langLabel = document.getElementById("lang-label");
    if (langLabel) {
      langLabel.textContent = currentLang === "ko" ? "KO / EN" : "EN / KO";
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

  document.getElementById("lang-toggle")?.addEventListener("click", () => {
    applyLanguage(currentLang === "ko" ? "en" : "ko");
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
