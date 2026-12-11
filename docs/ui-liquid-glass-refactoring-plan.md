# Q v2 웹 UI 전면 리팩토링 계획 (Liquid Glass UI 전환)

- **작성일:** 2026-12-11
- **상태:** Phase 0~6 구현 및 자동 검증 완료 (실브라우저·Wails 시각 검증 대기)
- **대상 범위:** `web/` React SPA UI 계층 전면 교체 (기존 UI 컴포넌트 및 피처 뷰 제거 후 Liquid Glass UI 기반 재구축)
- **관련 문서:** [프로젝트 청사진](./blueprint.md) · [제품 요구사항 정의서 (PRD)](./prd.md) · [HTTP API 및 이벤트 스펙](./specs/api-and-events.md) · [코드 리뷰 기록](./code-review-v2.md)
- **참조 스킬:** `react-tooling` (`references/liquid-glass-ui.md`, `references/frameworks-and-libraries.md`, `references/compiler-and-verification.md`), `react-development` (`state-and-effects`, `composition-and-legacy`, `state-ownership-and-actions`), `ui-design`, `interaction-design`, `web-frontend-tooling`, `session-scoped-cleanup`

> [!IMPORTANT]
> 본 계획은 기존 UI 프리미티브(`web/src/components/ui/*`)와 거대 단일 피처 뷰(`web/src/features/**`)를 부분 보수하지 않고 **전면 드러낸 뒤 Liquid Glass UI 기반으로 재구축**하는 전환 청사진입니다. 단, HTTP/SSE 클라이언트, 순수 도메인 헬퍼, Go 바이너리 임베드(`web/embed.go`), 데스크톱 런처 CSS 토큰 계약(`web/theme.css`)은 회귀 없이 그대로 보존합니다.

---

## 1. 배경 및 전환 전략 ("전면 교체 + 계약 보존")

### 1.1 현재 `web/` 현황과 전면 교체 사유

현재 `web/` 프런트엔드는 [package.json](../web/package.json), [vite.config.ts](../web/vite.config.ts), [tsconfig.json](../web/tsconfig.json) 기준으로 아래 기술 스택 위에서 동작합니다.

- **핵심 런타임/빌드:** React `19.1.0`, TypeScript `5.8.3`, Vite `6.3.5` (`@vitejs/plugin-react`), Tailwind CSS v4 (`@tailwindcss/vite` `4.1.8`), `@/` 경로 별칭, Vitest `3.1.4`
- **현재 UI 계층:** `@radix-ui/react-*` 7종 프리미티브, `class-variance-authority`, `tailwind-merge`, `lucide-react`, `react-markdown` + `rehype-highlight`

현재 스택 자체(React 19 + Tailwind CSS v4 + `@/` alias)는 Liquid Glass UI와 바로 호환되지만, 기존 UI 계층을 점진 패치 대신 전면 교체해야 하는 구조적 이유는 다음과 같습니다.

1. **거대 단일 뷰에 상태·통신·마크업이 혼재:** [RoomsView.tsx](../web/src/features/rooms/RoomsView.tsx)(2,020줄, `useState` 50개 이상 + 다수의 수동 미러/시퀀스 `ref` + SSE 구독 + 모바일/데스크톱 분기 + 생성/수정 모달 혼재), [StorageAndToolsSection.tsx](../web/src/features/settings/StorageAndToolsSection.tsx)(1,547줄), [CharactersView.tsx](../web/src/features/characters/CharactersView.tsx)(1,138줄), [ProvidersSection.tsx](../web/src/features/settings/ProvidersSection.tsx)(944줄), [SettingsView.tsx](../web/src/features/settings/SettingsView.tsx)(761줄), [ModelBehaviorSection.tsx](../web/src/features/settings/ModelBehaviorSection.tsx)(580줄)이 하나의 UI 트리에 강하게 결합되어 있습니다.
2. **시각·물리 인터랙션 모델 불일치:** 기존 Radix/shadcn 스타일의 평면 단색 프리미티브(`web/src/components/ui/*`)와 평면 서피스 중심 레이아웃은 `GlassLayer`, `GlassPopup`, `GlassLens`, WebGL2 굴절 및 스프링 물리를 전제로 하는 Liquid Glass UI 모델과 맞지 않습니다.
3. **정적 Hook 검증 및 경계 정리 부재:** `eslint-plugin-react-hooks` 같은 Hooks 린트가 구성되어 있지 않고, [App.tsx](../web/src/App.tsx) 섹션 전환 및 방 전환 시 세션/드래프트 경계 정리가 수동 `ref`와 다수 `useEffect`에 의존합니다.

### 1.2 전면 교체 대상 vs 보존 계약/자산

| 구분 | 대상 경로 및 파일 | 처리 방침 | 이유 및 유지 조건 |
| --- | --- | --- | --- |
| **전면 교체 (UI 프리미티브)** | `web/src/components/ui/*` (`button`, `badge`, `card`, `dialog`, `input`, `label`, `scroll-area`, `separator`, `switch`, `tabs`, `textarea`, `directory-picker-dialog`, `model-select`, `reasoning-select` UI, `character-avatar`), [theme-switcher.tsx](../web/src/components/theme-switcher.tsx), `@radix-ui/react-*` 7종 패키지 | **제거 후 교체** | `@ui-sdk/*` 및 Liquid Glass UI와의 포털·포커스·이벤트 충돌 방지를 위해 `@radix-ui/*`를 전부 제거하고 Liquid Glass UI + 네이티브 HTML/CSS(`<label>`, `overflow-y-auto`, 구분선)로 재구축 |
| **전면 교체 (셸 & 피처 뷰)** | [App.tsx](../web/src/App.tsx), `web/src/features/rooms/*` UI(`RoomsView`, `RoomSidePanel`, `RoomInspectorBody`, `RoomFileChanges`, `ToolCards`), `web/src/features/characters/CharactersView.tsx`, `web/src/features/knowledge/KnowledgeView.tsx`, `web/src/features/settings/*` UI(`SettingsView`, `ProvidersSection`, `ModelBehaviorSection`, `StorageAndToolsSection`) | **제거 후 분해 재구축** | 커스텀 Hook/Reducer로 상태 소유권을 분리하고 경량 화면·탭 컴포넌트로 재작성 |
| **전면 재정비 (전역 CSS)** | [index.css](../web/src/index.css) | **재정비** | 앱 셸 레이아웃, 유리 컨트롤용 배경 대비 레이어, `.hljs` 구문 강조 토큰 재정렬 |
| **보존 (API / SSE / 타입)** | `web/src/client/{api.ts, sse.ts, types.ts, client.test.ts}` | **그대로 보존** | 백엔드 [HTTP API 및 이벤트 스펙](./specs/api-and-events.md) 계약 유지 |
| **보존 (순수 도메인 헬퍼)** | [timelineActivity.ts](../web/src/features/rooms/timelineActivity.ts)(+ test), [acpHelpers.ts](../web/src/features/characters/acpHelpers.ts)(+ test), [autosave.ts](../web/src/features/settings/autosave.ts)(+ test), `reasoning-select`의 순수 함수(`findDiscoveredModel`, `reconcileReasoningEffort` + [reasoning-select.test.ts](../web/src/components/ui/reasoning-select.test.ts)), `web/src/lib/{mobile.ts, requestId.ts, utils.ts}`(+ tests), [markdown-content.tsx](../web/src/components/ui/markdown-content.tsx) 렌더링 계약(+ test) | **계약·테스트 보존** | `reasoning-select`는 순수 로직만 도메인 모듈로 분리해 테스트를 그대로 유지하고 UI만 교체 |
| **보존 (Go 임베드 & 런처 CSS 계약)** | [embed.go](../web/embed.go) (`DistFS()`, `ThemeCSS()`), [theme.css](../web/theme.css), [vite.config.ts](../web/vite.config.ts) (`preserveGitkeepPlugin`), [launcher.css](../desktop/launcher/launcher.css) 참조 변수, 모바일 진입 계약(`meta[name="q-ui-mode"]`, `/m`, `/mobile`, `visualViewport`) | **호환성 엄수** | `desktop/launcher/launcher.css`가 `web/theme.css`의 `--background`, `--foreground`, `--card`, `--card-foreground`, `--border`, `--primary`, `--primary-foreground`, `--muted-foreground`, `--destructive`, `--radius`, `.dark`를 직접 소비하므로 변수명과 의미를 유지 |
| **명시적 제외 범위** | `desktop/launcher/*`, `site/*`, Go 백엔드(`pkg/app`) | **변경 제외** | 비-React 런처·정적 사이트·서버 코어는 이번 리팩토링 대상 아님 |

---

## 2. Liquid Glass UI 자산 구성 및 디자인 원칙

### 2.1 레지스트리 구성 및 설치 전략

`https://liquidglass.onemorethink.dev/r/liquid-glass.json` 매니페스트 기준 전체 키트 구성은 다음과 같습니다.

- **추가 런타임 의존성:** `@ui-sdk/core@0.1.0-beta.13`, `@ui-sdk/react@0.1.0-beta.13`
- **설치 파일 (총 37개, `web/src/components/liquid-glass/` 하위):**
  - **코어 엔진 및 레이어:** `engine.ts`, `dom-snapshot.ts`, `glass-layer.tsx`, `glass-gather.ts`, `glass-sweep.ts`, `glass-wave-model.ts`, `glass-wave-renderer.ts`, `index.ts`
  - **캔버스 기반 컨트롤:** `controls/{Checkbox,Icon,RangeSlider,Switch}.tsx`, `controls/shared.ts`, `controls/glass/{draw,physics,runtime,tokens,useGlassCanvas}.ts`
  - **컴포넌트 키트:** `glass-button.tsx`, `glass-action-button.tsx`, `glass-button-group.tsx`, `glass-tabs.tsx`, `glass-lens.tsx`, `glass-badge.tsx`, `glass-card.tsx`, `glass-slide-to-confirm.tsx`, `glass-dialog.tsx`, `glass-dropdown-menu.tsx`, `glass-menu.tsx`, `glass-popover.tsx`, `glass-popup.tsx`, `glass-select.tsx`, `glass-input.tsx`, `glass-search.tsx`, `glass-accordion.tsx`, `glass-toast.tsx`, `glass-date-reel.tsx`

> [!NOTE]
> 현재 `web/`에는 `components.json` 및 `shadcn` CLI 설정이 없습니다. Phase 0에서 `components.json`을 추가한 뒤 `--dry-run`으로 복사 대상 파일과 의존성 diff를 먼저 감사하고 설치합니다. 복사된 `components/liquid-glass/*` 내부 구현은 가급적 직접 수정하지 않고, `props`, 클래스, 루트 테마 토큰 및 `components/app/*` 래퍼 조합으로 커스터마이징합니다.

### 2.2 시각 계층 및 표면 분리 원칙

`liquid-glass-ui.md`, `ui-design`, `interaction-design` 원칙에 따라 화면을 **유리 인터랙션 컨트롤 계층**과 **불투명 읽기·편집 서피스**로 엄격히 분리합니다.

- **Glass 컨트롤 계층 (조작·탐색·전환):**
  - 좌측 네비게이션 레일, 방 헤더/플로팅 툴바, 컴포저 액션 도크 (`GlassButton`, `GlassButtonGroup`, `GlassActionButton`)
  - 섹션·패널 탭 전환 (`GlassTabs` — Radix 비의존 순수 Liquid Glass 탭)
  - 선택기·메뉴·팝오버·다이얼로그 (`GlassSelect`, `GlassDropdownMenu`, `GlassMenu`, `GlassPopover`, `GlassPopup`, `GlassDialog`)
  - 불리언·범위·검색·접기·알림 컨트롤 (`Switch`, `Checkbox`, `RangeSlider`, `GlassSearch`, `GlassAccordion`, `GlassToast`)
  - 비가역적·파괴적 삭제 확인 (`GlassSlideToConfirm`)
  - 화면당 소수의 핵심 상태 배지 (`GlassBadge`) 및 선별적 플로팅 카드 (`GlassCard`)
- **불투명(Quiet, Opaque) 서피스 (장문 읽기·고밀도 폼):**
  - 채팅 타임라인 메시지 버블, 마크다운 본문 및 코드 블록
  - 파일 변경 diff(`RoomFileChanges`) 및 긴 아티팩트/도구 출력 본문
  - `Characters`, `Settings`, `Knowledge`의 밀도 높은 입력 폼 본문과 컨트롤을 담는 기본 레이아웃 패널

### 2.3 테마 동기화 및 WebGL2 인스턴스 예산

1. **테마 단일 소스 동기화:** [theme.css](../web/theme.css)의 OKLCH 시맨틱 토큰(데스크톱 런처 공유)과 `controls/glass/tokens.ts`의 라이트/다크 팔레트를 일치시키고, [ThemeProvider](../web/src/components/theme-provider.tsx)의 `resolvedTheme`를 단일 진실 공급원으로 연결합니다.
2. **평면 배경 대비 확보:** 단색 배경 위에서 `clear` 유리는 경계가 묻히기 쉬우므로 `tinted` 변형을 기본으로 두고, 앱 캔버스·사이드바·플로팅 도크 간 표면 대비를 설계합니다.
3. **모션 및 루트 초기화:** 루트 앱에서 `GlassStyles`를 1회 마운트하고, `setGlassTempo("default")`(기본 물리 템포)를 앱 표준으로 확정 적용하되 `@media (prefers-reduced-motion: reduce)`를 준수합니다.
4. **WebGL2 인스턴스 예산:** 타임라인의 모든 메시지 버블이나 리스트 수십 행에 개별 Glass를 씌우지 않습니다. 뷰포트 내 동시 활성 Glass 인스턴스를 셸·헤더·툴바·현재 포커스 컨트롤 수준으로 제한해 GPU/컨텍스트 부하를 통제하고, WebGL2 미지원 환경(일부 Linux WebKitGTK, 원격 웹뷰 등)의 CSS fallback을 필수로 검증합니다.

---

## 3. 새 프런트엔드 아키텍처 및 컴포넌트 맵

### 3.1 계층형 모듈 구조

```mermaid
flowchart TB
    subgraph Foundation["1. API · 도메인 순수 계층 (보존)"]
        Client["web/src/client/ (api · sse · types)"]
        Domain["도메인 순수 모듈 (timelineActivity · acpHelpers · autosave · reasoning · lib/*)"]
    end

    subgraph StateHooks["2. 피처 상태 · 라우트 · 세션 훅 계층 (신규)"]
        RouteHook["useAppRoute (History API URL 상태 · /m 접두어 보존)"]
        RoomsHook["useRoomsList · useRoomSession (useReducer + session-scoped-cleanup)"]
        CharsHook["useCharactersData (draft/dirty 분리)"]
        SettingsHook["useSettingsConfig (autosave 소유권 캡슐화)"]
    end

    subgraph Workspaces["3. 피처 워크스페이스 계층 (분해 재구축)"]
        RoomsWS["RoomsWorkspace + 분할 서브컴포넌트"]
        CharsWS["CharactersWorkspace + 폼/목록 분리"]
        KnowledgeWS["KnowledgeWorkspace"]
        SettingsWS["SettingsWorkspace + 7개 탭 모듈"]
    end

    subgraph UIKit["4. UI 어댑터 & 디자인 시스템 계층"]
        AppUI["components/app/* (ModelSelect · ReasoningSelect · DirectoryPicker · Avatar · Markdown)"]
        LiquidGlass["components/liquid-glass/* (GlassLayer · Controls · Glass* 키트)"]
        Theme["ThemeProvider + theme.css + index.css"]
    end

    Client --> StateHooks
    Domain --> StateHooks
    StateHooks --> Workspaces
    Workspaces --> AppUI
    Workspaces --> LiquidGlass
    AppUI --> LiquidGlass
    Theme --> LiquidGlass
    Theme --> Workspaces
```

### 3.2 상태·툴링 의사결정 (`react-tooling` 기준)

- **외부 상태/쿼리/폼/라우터 라이브러리 도입 보류 및 경량 History API 라우팅:** 1차 전면 교체에서는 Zustand, TanStack Query, React Hook Form, 외부 라우터 패키지를 추가하지 않습니다. Go 단일 인스턴스가 임베드하는 SPA 특성상, React 19의 `useReducer` + 커스텀 Hook + Context로 서버 캐시와 편집 초안(draft)의 소유권을 분리합니다. URL 기반 네비게이션은 `pkg/app/http.go`의 기존 SPA 폴백(`serveEmbeddedIndex`)을 활용하는 경량 타입 안전 훅 `useAppRoute`(`pushState`/`replaceState`/`popstate`)로 직접 구현합니다.
- **Radix UI 완전 제거:** `@ui-sdk/*` 및 Liquid Glass UI와의 포털·포커스·이벤트 충돌을 원천 차단하기 위해 기존 `@radix-ui/react-*` 7종(`dialog`, `label`, `scroll-area`, `separator`, `slot`, `switch`, `tabs`)을 모두 제거하고 Liquid Glass UI 및 네이티브 HTML/CSS 요소로 100% 대체합니다.
- **Hooks 정적 검증 추가:** Phase 0에서 ESLint 및 `eslint-plugin-react-hooks`를 도입해 리팩토링 중 Hook 규칙 위반이나 Effect 의존성 누락을 즉시 잡아냅니다. React Compiler 도입은 리팩토링과 회귀 검증이 안정화된 뒤 프로파일링 근거를 바탕으로 별도 판단합니다.

### 3.3 영역별 교체 매핑

#### A. 앱 셸 및 URL 라우팅 (`web/src/App.tsx`)
- `AppShell`, `NavRail` (`GlassButtonGroup` / `GlassButton`, 모든 아이콘 전용 버튼에 `aria-label` 부여), `ThemeSwitcher`, 전역 `GlassToast` 알림 호스트, 시스템 상태(Ready/Degraded) 인디케이터로 재구성합니다.
- `useAppRoute` 훅으로 History API 기반 URL 상태를 도입해 새로고침 및 브라우저 뒤로/앞으로가기를 지원합니다.
  - **데스크톱 경로 규약:** `/rooms`, `/rooms/:roomId`, `/characters`, `/characters/:id`, `/personas/:id`, `/knowledge` (`?tab=docs|search|skills`), `/settings/:tab` (`providers`, `models`, `storage`, `embeddings`, `tools`, `usage`, `raw`)
  - **모바일 계약 보존:** `/m` 또는 `/mobile` 접두어로 진입한 경우 접두어를 유지(`/m`, `/m/rooms/:roomId`)하고, `meta[name="q-ui-mode" content="mobile"]` 주입 시 `Rooms` 범위에 고정하며 `useIsMobileWeb` / `useMobileViewportStyle` 및 안전 영역(`safe-area-inset-bottom`) 계약을 유지합니다.

#### B. 앱 도메인 공용 컴포넌트 (`web/src/components/app/`)
- `ModelSelect`: `GlassSelect` + 검색 필터 조합(대량 모델 목록 탐색성 확보).
- `ReasoningSelect`: [reasoning-select.tsx](../web/src/components/ui/reasoning-select.tsx)에서 `findDiscoveredModel`, `reconcileReasoningEffort`를 순수 도메인 모듈로 분리해 [reasoning-select.test.ts](../web/src/components/ui/reasoning-select.test.ts)를 유지하고, UI 컨트롤은 `GlassSelect` / `GlassTabs`로 재구축.
- `DirectoryPickerDialog`: `GlassDialog` + `GlassInput` + `GlassButton`으로 재작성.
- `CharacterAvatar`: 아바타 이미지/폴백 아이콘 및 업로드 상태 배지 정돈.
- `MarkdownContent`: 불투명 서피스 위 가독성 중심 타이포그래피와 `.hljs` 라이트/다크 토큰을 유지.

#### C. `Rooms` 워크스페이스 (`web/src/features/rooms/` — [RoomsView.tsx](../web/src/features/rooms/RoomsView.tsx) 2,020줄 해체)
- **Hooks:**
  - `useRoomsList.ts`: 방 목록, 선택된 방 ID, 생성/수정용 메타데이터(`personas`, `characters`, `models`, `providers`, `defaultRoles`, `decisionModels`) 로드.
  - `useRoomSession.ts`: `useReducer`로 `detail`, `messages`, `nextBeforeSeq`, `memories`, `roomUsage`, `toolInvocations`, `pendingApprovals`, `pendingQuestions`, `streaming`, `liveThinking`, `actorPhase`, `activeTurn` 전이를 통합 관리. 방 전환·SSE 재연결 시 `session-scoped-cleanup` 패턴(세대 시퀀스 토큰 + 구독 teardown)을 적용해 구 `RoomsView`의 수동 미러 `ref`(`selectedRoomIdRef`, `membersRef`)를 제거.
- **분리 UI 컴포넌트:**
  - `RoomsWorkspace.tsx` (데스크톱 2~3열 / 모바일 리스트↔채팅 전환 레이아웃 조율)
  - `RoomListPane.tsx` (방 목록, `GlassSearch`, 새 방 `GlassButton`, 삭제 트리거)
  - `RoomHeader.tsx` (방 제목/참여자 역할/상태, 설정 편집, Compact `GlassActionButton`, 인스펙터 토글)
  - `ChatTimeline.tsx` & `MessageBubbleRow.tsx` (불투명 메시지 버블, 이전 메시지 더 불러오기, 실패 턴 재시도 배너)
  - `ToolCards.tsx` 재작성: `TurnActivityDisclosure` (`GlassAccordion` 기반), `ApprovalRequestCard`, `UserQuestionCard`, `LoomArtifactDrawer` (`GlassDialog`/드로어)
  - `ChatComposer.tsx` (하단 플로팅 Glass 도크 + 자동 높이 입력 + Send/Stop `GlassButton` / `GlassActionButton`)
  - [RoomSidePanel.tsx](../web/src/features/rooms/RoomSidePanel.tsx) 재작성: 순수 `GlassTabs`(State / File Changes)와 네이티브 스크롤 컨테이너(`overflow-y-auto`, Radix `ScrollArea` 제거)를 적용하고, 기존 `role="separator"` 키보드(`ArrowLeft`/`ArrowRight`/`Home`/`End`)·포인터 리사이즈와 `ResizeObserver` 기반 오버레이 전환 계약 및 [RoomInspectorBody.tsx](../web/src/features/rooms/RoomInspectorBody.tsx) / [RoomFileChanges.tsx](../web/src/features/rooms/RoomFileChanges.tsx) 계약 유지
  - `RoomCreateDialog.tsx`, `RoomEditDialog.tsx`, `RoomDeleteDialog.tsx` (`GlassDialog` 기반; 방 삭제 등 비가역 삭제 확인에 `GlassSlideToConfirm` 적용, 반면 빈도가 높은 `ApprovalRequestCard` 도구 승인/거절은 빠른 원클릭/키보드 버튼 유지)
- **AI 인터랙션 품질 보강 (`ai-interaction.md` & [code-review-v2.md](./code-review-v2.md)):**
  - 스트리밍 중 버블(`streaming…`)과 확정 메시지, Stop 버튼이 중단하는 대상(현 턴 중단)을 시각·텍스트로 명확히 구분합니다.
  - [code-review-v2.md](./code-review-v2.md)에 기록된 이전 턴의 재개 불가 승인/질문 노출 이슈(P3)에 대비해, 재개 가능 여부에 따른 비활성/만료 표현을 카드 계약에 수용합니다.

#### D. `Characters & Personas` (`web/src/features/characters/` — [CharactersView.tsx](../web/src/features/characters/CharactersView.tsx) 1,138줄 해체)
- `useCharactersData.ts`: 목록 조회, 선택 항목 전환, `dirty` 상태 추적(저장 전 다른 캐릭터/페르소나 전환 시 경고 또는 드래프트 보호).
- `CharactersWorkspace.tsx`, `EntityListPane.tsx` (`GlassTabs`: Characters / Personas), `ProfilePhotoField.tsx`.
- `CharacterEditorForm.tsx`: 기본 정보, 모델/추론/ACP 설정, Tool Access(`Switch` + `Checkbox`), 페르소나별 첫인상/설정(`GlassAccordion`), 저장(`GlassActionButton`), 비가역 삭제 확인 다이얼로그(`GlassSlideToConfirm`).
- `PersonaEditorForm.tsx`: 페르소나 편집 및 저장/삭제(`GlassSlideToConfirm` 확인 다이얼로그 포함).

#### E. `Knowledge & Skills` (`web/src/features/knowledge/` — [KnowledgeView.tsx](../web/src/features/knowledge/KnowledgeView.tsx) 재구축)
- `KnowledgeWorkspace.tsx`: `GlassTabs`(Knowledge Docs / Search Test / Agent Skills) + `GlassSearch` + 문서 등록 `GlassActionButton` + 불투명 문서/검색 히트/스킬 카드(문서 삭제 확인 시 `GlassSlideToConfirm` 적용 가능).

#### F. `Settings` (`web/src/features/settings/` — 총 4,032줄 4개 파일 해체)
- `useSettingsConfig.ts`: [autosave.ts](../web/src/features/settings/autosave.ts) 소유권을 훅 내부로 캡슐화하고, `cfg`와 `rawJson` 편집 충돌 및 `restartFields` 배너·`GlassToast` 상태를 일관되게 관리.
- `SettingsWorkspace.tsx` (`GlassTabs`) 아래 7개 독립 탭 컴포넌트로 분해:
  - `ProvidersTab.tsx` (+ `ProviderEditorDialog.tsx`)
  - `ModelsAndRolesTab.tsx`
  - `StorageAndServerTab.tsx`
  - `EmbeddingsTab.tsx`
  - `ToolsAndMcpTab.tsx`
  - `UsageTab.tsx`
  - `RawJsonTab.tsx`

---

## 4. 단계별 실행 로드맵 (Phase 0 ~ Phase 6)

| 단계 | 목표 | 핵심 산출물 | 게이트(통과 기준) |
| --- | --- | --- | --- |
| **Phase 0** | 기반 구축 & 기준선 확보 | `components.json`, `components/liquid-glass/*`, ESLint(`react-hooks`), 기준선 캡처 | `pnpm --dir web install`, `typecheck`, `lint`, `build` 성공 + `--dry-run` 감사 완료 |
| **Phase 1** | 토큰 · 셸 · 라우트 · 공용 컴포넌트 | `theme.css` 호환 확인, `index.css`, `tokens.ts`, `useAppRoute`, `AppShell`, `components/app/*` | 라이트/다크·모바일 셸·URL 라우팅(`/m` 포함) + `launcher.css` 호환 확인 + 단위 테스트 통과 |
| **Phase 2** | `Rooms` 전면 재구축 | `useRoomsList`, `useRoomSession`, `RoomsWorkspace` 일체, `ToolCards`, `RoomSidePanel`, `RoomDeleteDialog`(`GlassSlideToConfirm`) | SSE 스트리밍/승인/질문/리사이즈/URL 동기화/모바일 전환 동작 + `useRoomSession` 테스트 통과 |
| **Phase 3** | `Characters & Personas` 재구축 | `useCharactersData`, `CharactersWorkspace`, 에디터 폼 2종 | 생성/수정/아바타 업로드/Tool Access/dirty 보호 확인 |
| **Phase 4** | `Knowledge & Skills` 재구축 | `KnowledgeWorkspace` 및 3개 탭 | 문서 인덱싱/삭제/하이브리드 검색/스킬 조회 확인 |
| **Phase 5** | `Settings` 분해 및 재구축 | `useSettingsConfig`, `SettingsWorkspace`, 7개 탭 모듈 | 오토세이브·재시작 필요 안내·Raw JSON·프로바이더/MCP 편집 확인 |
| **Phase 6** | 레거시 철거 · 의존성 완전 제거 · 최종 검증 | 구 `components/ui/*`·구 뷰 완전 삭제, `@radix-ui/*` 7종 및 `class-variance-authority` 제거 | `web/package.json`에 `@radix-ui/*` 0개 + `task test:all`, `task build:q`, `task build:desktop`, 브라우저·웹뷰·접근성 최종 통과 |

### Phase별 상세 실행 항목

- **Phase 0 — 기반 구축 & 기준선 확보**
  1. 현행 기준선 기록: `task test:all`, `pnpm --dir web build` 실행 결과와 `web/dist` 번들 크기, 데스크톱(라이트/다크)·모바일(`/m`) 화면 스크린샷 저장.
  2. `web/components.json` 구성 후 `pnpm --dir web exec shadcn add https://liquidglass.onemorethink.dev/r/liquid-glass.json --dry-run`으로 파일 목록·의존성(`@ui-sdk/core`, `@ui-sdk/react`) 검증 후 설치 및 `pnpm-lock.yaml` 커밋 준비.
  3. ESLint + `eslint-plugin-react-hooks` 설정 및 `web/package.json`에 `"lint"` 스크립트 추가.
  4. 루트에 `GlassStyles` 마운트, `setGlassTempo("default")` 초기화, WebGL2 fallback 동작 스모크 체크.
  - **Phase 0 완료 기록 (2026-12-11):**
    - 기준선(`web/dist`): JS `901.24 kB` (`gzip 264.19 kB`), CSS `45.02 kB` (`gzip 8.51 kB`), Vitest 9개 파일 / 50개 테스트 통과.
    - Phase 0 적용 후(`web/dist`): `components.json` · Liquid Glass 37개 파일(`@ui-sdk/core@0.1.0-beta.13`, `@ui-sdk/react@0.1.0-beta.13`) · ESLint(`eslint-plugin-react-hooks`) · `<GlassStyles />` + `setGlassTempo("default")` · [liquidGlass.test.tsx](../web/src/lib/liquidGlass.test.tsx) 반영 후 `typecheck`, `lint`, `test`(10개 파일 / 52개 테스트), `build`(JS `904.36 kB` / CSS `102.17 kB`, `index.html` 및 `.gitkeep` 유지) 통과.
    - `mobile.ts`의 `useMobileViewportStyle`을 `useSyncExternalStore`로 정리해 `react-hooks/set-state-in-effect` 해소. 구 UI 8개 파일에 대한 임시 ESLint override는 Phase 6에서 제거 예정.
    - `pnpm --dir web audit` 결과 런타임 의존성 취약점 0건, 기존 devDependency(`vitest`/`tinypool`/`@vitest/mocker`) 권고 5건(2 critical, 3 moderate) 확인.
- **Phase 1 — 토큰 · 셸 · URL 라우트 · 공용 도메인 컴포넌트 교체**
  1. [theme.css](../web/theme.css)의 런처 공유 CSS 변수 계약을 유지하면서 `controls/glass/tokens.ts`와 [index.css](../web/src/index.css)의 표면·배경·포커스·`.hljs` 토큰 정렬.
  2. [ThemeProvider](../web/src/components/theme-provider.tsx)의 `resolvedTheme`를 Liquid Glass 테마 상태와 연동.
  3. `useAppRoute` 구현(History API 경로/파라미터 파싱, `popstate`, `/m`·`/mobile` 접두어 보존) 및 단위 테스트 작성.
  4. `AppShell`, `NavRail`, `ThemeSwitcher`, `GlassToast` 및 `components/app/*`(`ModelSelect`, `ReasoningSelect`, `DirectoryPickerDialog`, `CharacterAvatar`, `MarkdownContent`) 구축.
  - **Phase 1 완료 기록 (2026-12-11):**
    - [theme-provider.tsx](../web/src/components/theme-provider.tsx)에 `data-theme` 동기화 추가, [index.css](../web/src/index.css)에 `.app-shell-canvas` 및 `--surface-quiet`/`--surface-elevated` 추가([theme.css](../web/theme.css) 런처 변수 계약 불변 유지).
    - [route.ts](../web/src/lib/route.ts) + [route.test.ts](../web/src/lib/route.test.ts) (`useAppRoute` History API 라우팅 및 `/m`·`/mobile` 접두어 보존) 구현.
    - [AppShell.tsx](../web/src/components/app/AppShell.tsx) (`GlassTabs` 수직 레일 + `GlassToaster` + `ThemeSwitcher`), [App.tsx](../web/src/App.tsx), [reasoning.ts](../web/src/lib/reasoning.ts), `web/src/components/app/*` (`ModelSelect`, `ReasoningSelect`, `DirectoryPickerDialog`, `CharacterAvatar`, `MarkdownContent`) 및 [appPrimitives.test.tsx](../web/src/components/app/appPrimitives.test.tsx) 구축 완료(신규 코드 `@radix-ui/*` 0건).
    - 검증 결과: `typecheck` 0건, `lint` 0건, `test` 12개 파일 / 61개 테스트 통과, `vite build` 통과(JS `1,163.63 kB` / CSS `104.39 kB`), `go test ./pkg/app -run TestMobileWeb` 및 `desktop` `go test ./...` 통과.
- **Phase 2 — `Rooms` 전면 재구축**
  1. `useRoomsList` + `useRoomSession`(reducer + `session-scoped-cleanup`) 추출 및 방 전환/SSE 레이스 단위 테스트 추가.
  2. `RoomsWorkspace`, `RoomListPane`, `RoomHeader`, `ChatTimeline`, `MessageBubbleRow`, `ChatComposer`, `ToolCards`, `RoomSidePanel`, 생성/수정/삭제 다이얼로그(`RoomDeleteDialog`에 `GlassSlideToConfirm` 포함)를 새 계층으로 교체하고 `/rooms/:roomId` 및 `/m/rooms/:roomId` URL과 동기화.
  3. 데스크톱 사이드 패널 리사이즈(`RoomInspectorBody.test.tsx` 포함), 모바일 `/m` 전환 및 가상 키보드 뷰포트(`useMobileViewportStyle`) 확인.
  - **Phase 2 완료 기록 (2026-12-12):**
    - 구 `RoomsView.tsx`(2,020줄) 완전 제거 및 `eslint.config.js` 내 `RoomsView.tsx`·`RoomFileChanges.tsx`·`ToolCards.tsx` 임시 override 제거.
    - [useRoomsList.ts](../web/src/features/rooms/hooks/useRoomsList.ts), [useRoomSession.ts](../web/src/features/rooms/hooks/useRoomSession.ts)(`roomSessionReducer` + [useRoomSession.test.ts](../web/src/features/rooms/hooks/useRoomSession.test.ts)), [RoomsWorkspace.tsx](../web/src/features/rooms/RoomsWorkspace.tsx), `web/src/features/rooms/components/*` (`RoomListPane`, `RoomHeader`, `ChatTimeline`, `ChatComposer`, `RoomCreateDialog`, `RoomEditDialog`, `GlassSlideToConfirm` 기반 `RoomDeleteDialog`), [RoomSidePanel.tsx](../web/src/features/rooms/RoomSidePanel.tsx)(`GlassTabs`), [RoomInspectorBody.tsx](../web/src/features/rooms/RoomInspectorBody.tsx), [RoomFileChanges.tsx](../web/src/features/rooms/RoomFileChanges.tsx), [ToolCards.tsx](../web/src/features/tools/ToolCards.tsx)(superseded turn `stale` 표시 포함), [roomsComponents.test.tsx](../web/src/features/rooms/roomsComponents.test.tsx) 구축 및 [App.tsx](../web/src/App.tsx) URL 동기화 연결 완료.
    - 검증 결과: `typecheck` 0건, `lint` 0건, `test` 14개 파일 / 67개 테스트(`RoomInspectorBody.test.tsx`·`timelineActivity.test.ts`·신규 테스트 포함) 통과, `vite build` 통과.
- **Phase 3 — `Characters & Personas` 전면 재구축**
  1. `useCharactersData` 추출 및 dirty draft 전환 가드 구현.
  2. `CharactersWorkspace`, `EntityListPane`, `CharacterEditorForm`, `PersonaEditorForm` 구축 및 `acpHelpers.test.ts` 통과 확인.
  - **Phase 3 완료 기록 (2026-12-12):** 구 `CharactersView.tsx`(1,138줄) 제거 및 [useCharactersData.ts](../web/src/features/characters/hooks/useCharactersData.ts), [CharactersWorkspace.tsx](../web/src/features/characters/CharactersWorkspace.tsx), `components/{ProfilePhotoField,CharacterEditorForm,PersonaEditorForm,DeleteEntityDialog}.tsx` (`GlassActionButton`·`Switch`·`GlassSlideToConfirm`·dirty-draft 보호·URL 라우팅) 및 [charactersComponents.test.tsx](../web/src/features/characters/charactersComponents.test.tsx) 구축 완료.
- **Phase 4 — `Knowledge & Skills` 전면 재구축**
  1. `KnowledgeWorkspace`에 `GlassTabs`, `GlassSearch`, `GlassActionButton` 적용 및 3개 탭 구현.
  - **Phase 4 완료 기록 (2026-12-12):** 구 `KnowledgeView.tsx`(217줄) 제거 및 [KnowledgeWorkspace.tsx](../web/src/features/knowledge/KnowledgeWorkspace.tsx) (`GlassTabs`·`GlassInput`·`GlassActionButton`·`GlassSlideToConfirm` 삭제 확인·`/knowledge?tab=...` URL 라우팅) 및 [knowledgeWorkspace.test.tsx](../web/src/features/knowledge/knowledgeWorkspace.test.tsx) 구축 완료. (`typecheck` 0건, `lint` 0건, `test` 16개 파일 / 70개 테스트 통과, `vite build` 통과)
- **Phase 5 — `Settings` 전면 분해 및 재구축**
  1. `useSettingsConfig`로 `autosave` 및 `rawJson` 동기화 소유권 분리 (`autosave.test.ts` 유지 및 훅 테스트 보강).
  2. 8개 탭 모듈을 순차 구축하며 `StorageAndToolsSection.tsx`와 `ProvidersSection.tsx`의 과밀 폼을 단계형 그룹과 불투명 카드 섹션으로 재정리.
  - **Phase 5 완료 기록 (2026-12-12):**
    - [route.ts](../web/src/lib/route.ts)(+ [route.test.ts](../web/src/lib/route.test.ts))에 `behavior` 설정 탭 라우트 추가.
    - 구 `SettingsView.tsx`(761줄), `ProvidersSection.tsx`(944줄), `ModelBehaviorSection.tsx`(580줄), `StorageAndToolsSection.tsx`(1,547줄) 완전 제거.
    - [settingsHelpers.ts](../web/src/features/settings/settingsHelpers.ts), [useSettingsConfig.ts](../web/src/features/settings/hooks/useSettingsConfig.ts)(`rawJsonDirty` 추적 및 비동기 로딩), [SettingsWorkspace.tsx](../web/src/features/settings/SettingsWorkspace.tsx)(`GlassTabs`), `components/{ModelsAndRolesTab,ModelBehaviorTab,ProvidersTab,EmbeddingsTab,ToolsAndMcpTab,StorageAndServerTab,UsageTab,RawJsonTab,settingsStyles}.ts(x)`, [settingsWorkspace.test.tsx](../web/src/features/settings/settingsWorkspace.test.tsx) 구축 및 [App.tsx](../web/src/App.tsx) URL 동기화 연결 완료.
- **Phase 6 — 레거시 완전 철거 · 의존성 정리 · 최종 검증**
  1. 구 `web/src/components/ui/*` 및 구 피처 단일 파일(`RoomsView`, `CharactersView`, `KnowledgeView`, `SettingsView`, `ProvidersSection`, `ModelBehaviorSection`, `StorageAndToolsSection`) 완전 삭제.
  2. `@radix-ui/react-dialog`, `@radix-ui/react-label`, `@radix-ui/react-scroll-area`, `@radix-ui/react-separator`, `@radix-ui/react-slot`, `@radix-ui/react-switch`, `@radix-ui/react-tabs` 7종 전부 및 `class-variance-authority` 등 미사용 패키지를 `web/package.json`에서 제거(`@radix-ui/*` 잔존 0개 확인)한 뒤 `pnpm --dir web install` 및 `pnpm --dir web audit` 실행.
  3. 전체 정적 검사, Go 임베드 빌드(`task build:q`, `task build:desktop`), 브라우저·Wails 데스크톱·접근성 최종 검증.
  - **Phase 6 완료 기록 (2026-12-12):**
    - [acpHelpers.ts](../web/src/features/characters/acpHelpers.ts) 및 [acpHelpers.test.ts](../web/src/features/characters/acpHelpers.test.ts)의 `@/components/ui/reasoning-select` 참조를 `@/lib/reasoning`으로 이전하고, [reasoning.test.ts](../web/src/lib/reasoning.test.ts) 및 [MarkdownContent.test.tsx](../web/src/components/app/MarkdownContent.test.tsx)를 신규 위치로 이관.
    - 구 `web/src/components/ui/*` 디렉터리 전체 및 `web/src/components/theme-switcher.tsx` 삭제, [eslint.config.js](../web/eslint.config.js) 내 임시 레거시 override 블록 완전 제거(`src/**` 내 `@/components/ui`·`@radix-ui`·`class-variance-authority` 잔존 0건 확인).
    - `pnpm --dir web remove`로 `@radix-ui/react-*` 7종 및 `class-variance-authority` 완전 제거([package.json](../web/package.json)·[pnpm-lock.yaml](../web/pnpm-lock.yaml) 내 `@radix-ui` 잔존 0건 확인), [theme.css](../web/theme.css) 변경 0건 확인.
    - **정적·단위·빌드 검증 결과:**
      - `pnpm --dir web typecheck`: 오류 0건
      - `pnpm --dir web lint`: 오류/경고 0건 (레거시 예외 0건)
      - `pnpm --dir web test`: **17개 테스트 파일 / 73개 테스트 전부 통과**
      - `pnpm --dir web build`: 성공 (`dist/index.html` `0.50 kB`, CSS `103.27 kB` / gzip `17.04 kB`, main JS `1,390.06 kB` / gzip `437.82 kB`, `runtime` `21.59 kB`, `sheet-presentation` `38.22 kB`; `web/dist/.gitkeep` 보존) — Phase 0 기준선 대비 변화: CSS `+58.25 kB`, main JS `+488.82 kB` (WebGL2 셰이더·캔버스 물리·`@ui-sdk/*` 포함)
      - `pnpm --dir web audit --prod`: 프로덕션 런타임 취약점 0건 (`pnpm audit` 전체는 기존 `vitest` 하위 `tinypool`/`@vitest/mocker` devDependency 5건)
      - Go·데스크톱 검증: `go vet ./...`, `go test ./...`, `desktop/` `go test ./...`, `go build -o bin/q.exe ./cmd/q`, `desktop/` `go build -ldflags "-H windowsgui" -o ../bin/q-desktop.exe .` 모두 종료 코드 0 통과
    - **미검증 수동 항목 (§6.2):** 실브라우저/Wails WebView 내 WebGL2 비활성 폴백, `prefers-reduced-motion: reduce` 시각·감속 확인, 장문 스트리밍 FPS 체감, 데스크톱 런처 창 시각 확인은 수동 확인 대기.
  - **후속 마감 기록 (2026-12-12, 공식 가이드 정렬 & Work Sessions 런처 Liquid Glass 전환):**
    - [glassStyles.ts](../web/src/components/app/glassStyles.ts)(`GLASS_PRIMARY_CLASS`·`GLASS_DANGER_CLASS`) 도입: 다크 모드 `--primary-foreground` 흑색 텍스트 충돌을 제거하고 Primary/긴급 파괴적 버튼만 유채색 `material="tinted"` + 흰색 텍스트를 사용하도록 통일.
    - 보조/툴바/취소 버튼 및 `GlassInput` 전체를 공식 기본값 `material="clear"`로 환원하고, `GlassButton` `icon`/`iconPosition="start"` 및 `GlassActionButton` `icon`+순수 문자열 라벨 규격으로 정렬.
    - [desktop/launcher/](../desktop/launcher/launcher.css)([index.html](../desktop/launcher/index.html), [launcher.css](../desktop/launcher/launcher.css), [launcher.js](../desktop/launcher/launcher.js))의 Work Sessions 런처 UI에도 반투명 프로스트 글래스 헤더·카드·알약 버튼(`#ffffff` 텍스트 primary pill)과 테마 전환(`Auto`/`Light`/`Dark`)을 적용.
    - 재검증 및 패키징: `typecheck`·`lint`·`test`(17파일 73개)·`desktop go test`(1.176s) 통과 후 `task package:windows`로 [Q-2.0.0-windows-arm64-setup.exe](../bin/Q-2.0.0-windows-arm64-setup.exe)(`36,882,662` bytes) 재패키징 완료.

---

## 5. 리스크 및 대응 방안

| 리스크 | 영향 | 대응 방안 |
| --- | --- | --- |
| **WebGL2 컨텍스트 한도 및 스트리밍 중 프레임 저하** | 채팅 응답 스트리밍(`bubble.delta` / `thinking.delta`) 중 버벅임 또는 캔버스 렌더링 손실 | 타임라인 버블·리스트 행에 개별 Glass 적용 금지(크롬·툴바·포커스 컨트롤로 제한), Phase 2 완료 시 스트리밍 부하 프로파일링 실시 |
| **Wails v3 OS별 웹뷰 차이 및 WebGL2 미지원 폴백** | Linux WebKitGTK 또는 원격 브라우저에서 굴절 셰이더 실패·시각 깨짐 | `prefers-reduced-motion` 및 WebGL2 비활성 조건에서 Liquid Glass CSS fallback 시각·대비 검증 |
| **`web/theme.css` 변경으로 인한 `desktop/launcher` 파손** | 데스크톱 work-session 런처 UI 스타일 깨짐 | [embed.go](../web/embed.go)의 `ThemeCSS()`가 노출하는 변수 계약을 불변으로 유지하고 Phase 1·6에서 런처 화면 확인 |
| **평면 단색 배경 위 유리 컨트롤 시인성 저하** | 라이트/다크 모두에서 버튼·탭 경계 식별 곤란 | `tinted` 변형 기본 사용, 캔버스·패널 명도 계층 분리, 실제 표면 위 텍스트·포커스 링 대비 측정 |
| **`@ui-sdk/*` 베타(`0.1.0-beta.13`) API·버전 변동 및 포털/포커스 충돌** | 예기치 않은 업스트림 변경, 또는 잔존 Radix 프리미티브와의 포털·포커스 충돌 | `pnpm-lock.yaml`에 버전 고정, `components/liquid-glass/`와 피처 사이에 `components/app/` 어댑터 경계 유지, `@radix-ui/*` 7종 완전 제거 |
| **`GlassSlideToConfirm` 접근성 및 저모션 호환성** | 터치/키보드 조작 불일치 또는 `prefers-reduced-motion` 환경에서 확인 실패 | 키보드 대체 조작·스크린리더 레이블·드래그 중간 해제 시 스프링 복귀 및 저모션 상태 동작 실측 |
| **전면 교체 중 기존 기능 회귀** | SSE 레이스, 승인/질문 복구, autosave 타이머 누수, 모바일 뷰포트 오동작 | `client/`·도메인 순수 모듈·기존 테스트 100% 보존, Phase별 수직 기능 점검 후 다음 단계 진행 |

---

## 6. 검증 전략 및 완료 기준 (Definition of Done)

### 6.1 정적 · 단위 · 빌드 검증

- `pnpm --dir web typecheck` (`tsc --noEmit`) — 오류 0건
- `pnpm --dir web lint` (`eslint .` + `eslint-plugin-react-hooks`) — 오류 0건
- `pnpm --dir web test` (`vitest run`) — 기존 테스트([client.test.ts](../web/src/client/client.test.ts), [timelineActivity.test.ts](../web/src/features/rooms/timelineActivity.test.ts), [RoomInspectorBody.test.tsx](../web/src/features/rooms/RoomInspectorBody.test.tsx), [acpHelpers.test.ts](../web/src/features/characters/acpHelpers.test.ts), [autosave.test.ts](../web/src/features/settings/autosave.test.ts), [reasoning-select.test.ts](../web/src/components/ui/reasoning-select.test.ts), [markdown-content.test.tsx](../web/src/components/ui/markdown-content.test.tsx), [mobile.test.ts](../web/src/lib/mobile.test.ts), [requestId.test.ts](../web/src/lib/requestId.test.ts)) 및 신규 `useAppRoute`·`useRoomSession`·폼 상태 테스트 전부 통과
- `web/package.json` 및 `web/pnpm-lock.yaml`에 `@radix-ui/*` 패키지가 0건인지 확인
- `pnpm --dir web build` (`vite build`) — `web/dist/index.html` 및 `web/dist/.gitkeep` 생성 확인, 번들 크기 비교 기록
- `pnpm --dir web audit` — 신규 의존성(`@ui-sdk/core`, `@ui-sdk/react` 등) 취약점 확인
- `task test:all`, `task build:q`, `task build:desktop` — Go `embed` 포함 전체 빌드·테스트 통과

### 6.2 브라우저 · 데스크톱 · 접근성 실증 검증

- **다중 타깃 실측:** 데스크톱 브라우저(라이트/다크 테마), Wails v3 데스크톱 앱(메인 UI + 런처 창), 모바일 웹(`/m` 경로 및 `390px` 뷰포트 + 가상 키보드 리사이즈)에서 직접 동작 확인.
- **폴백 & 모션:** `prefers-reduced-motion: reduce` 활성화 상태와 WebGL2 비활성 상태에서의 CSS fallback 가독성·레이아웃 확인.
- **URL 라우팅 & 새로고침:** `/rooms/:roomId`, `/characters/:id`, `/settings/providers`, `/m/rooms/:roomId` 직접 진입, 새로고침, 브라우저 뒤로/앞으로가기 동작 확인.
- **키보드 & 접근성:** Tab 탐색 순서, 포커스 링 가시성, 다이얼로그 `Esc` 닫기 및 포커스 복원, 모든 아이콘 전용 버튼의 `aria-label`, `RoomSidePanel` 리사이즈 세퍼레이터 키보드 조작, `GlassSlideToConfirm` 드래그·중간 해제 스프링 복귀·키보드 조작 확인.
- **스트리밍 반응성:** 긴 대화 방에서 실시간 `thinking.delta` / `bubble.delta` / 도구 호출 카드가 동시에 갱신되는 동안 입력창 타이핑·스크롤 지연이 없는지 확인.

---

## 7. 확정된 설계 결정 사항 (Confirmed Decisions)

아래 4가지 설계 결정이 확정되었으며, Phase 0~6 구현 전반에 걸쳐 고정 기준으로 적용합니다.

| 항목 | 확정 방향 | 구체적 구현 원칙 |
| --- | --- | --- |
| **1. 파괴적 액션 확인 UI** | `GlassSlideToConfirm` 도입 | 방 삭제, 캐릭터/페르소나/지식 문서 삭제 등 비가역적 삭제 확인 다이얼로그에 `GlassSlideToConfirm` 적용 *(도구 승인/거절은 빈도가 높고 키보드 효율이 중요하므로 빠른 원클릭/키보드 버튼 유지)* |
| **2. 모션 템포 (`setGlassTempo`)** | 기본 물리 템포(`default`) | 앱 초기화 시 `setGlassTempo("default")` 적용, `@media (prefers-reduced-motion: reduce)` 존중 |
| **3. 네비게이션 URL 상태** | History API 기반 URL 라우팅 도입 | 외부 라우터 패키지 없이 `useAppRoute` 훅(`pushState`/`replaceState`/`popstate`)과 `pkg/app/http.go` SPA 폴백을 결합해 `/rooms/:roomId`, `/characters/:id`, `/personas/:id`, `/knowledge?tab=...`, `/settings/:tab` 및 `/m`·`/mobile` 접두어 지원 |
| **4. Radix UI 처리** | `@radix-ui/*` 100% 완전 제거 | `@ui-sdk/*` 및 Liquid Glass UI와의 충돌을 막기 위해 `@radix-ui/react-*` 7종을 모두 제거하고 Liquid Glass UI(`GlassDialog`, `GlassTabs`, `GlassSelect`, `Switch`, `Checkbox` 등) + 네이티브 HTML/CSS(`<label>`, `overflow-y-auto`, 구분선)로 완전 대체 |
