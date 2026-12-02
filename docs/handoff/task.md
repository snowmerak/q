# Task: Frontend ACP Provider Configuration and Character/Room Model & Reasoning Integration

## 1. Objective
Add full frontend support for Agent Client Protocol (`acp`) providers cleanly matching the new backend contract:
1. ACP provider presets (`AGY ACP`, `Codex ACP`, `Grok ACP`, `ACP (Custom)`) and configuration form (`type: "acp"`) in `ProvidersSection`.
2. Integrated Provider (ACP included) filter + Model + Reasoning Effort + conditional ACP Mode controls in `CharactersView` and `RoomsView`.
3. `providers` & `capabilities.acp` support in `client/types.ts`, `client/api.ts`, and `SettingsView` discovered models list, plus Vitest tests.

## 2. Target Files (Strict Scope)
Only create or modify files within these paths:
- `web/src/client/types.ts`
- `web/src/client/api.ts`
- `web/src/client/client.test.ts`
- `web/src/features/settings/ProvidersSection.tsx`
- `web/src/features/settings/SettingsView.tsx`
- `web/src/features/characters/CharactersView.tsx`
- `web/src/features/characters/acpHelpers.ts` (new helper for provider/model/mode filtering + tests, if helpful)
- `web/src/features/characters/acpHelpers.test.ts` (new)
- `web/src/features/rooms/RoomsView.tsx`

Do NOT modify backend `.go` files or install new npm packages. Remember Vitest runs without `jsdom` or `@testing-library/react` (use pure unit tests and/or `react-dom/server` `renderToStaticMarkup`).

## 3. Specs & Constraints

### A. Types & API Client (`web/src/client/types.ts`, `web/src/client/api.ts`)
- In `web/src/client/types.ts`:
  - Add:
    ```ts
    export type ACPPermissionPolicy = "inherit" | "allow" | "reject";

    export interface ACPProviderConfig {
      command?: string;
      args?: string[];
      environment?: Record<string, string>;
      working_directory?: string;
      model?: string;
      mode?: string;
      permission_policy?: ACPPermissionPolicy | "";
      init_timeout?: string;
    }

    export interface ACPCapabilities {
      available_modes?: string[];
      default_mode?: string;
      agent_name?: string;
      agent_version?: string;
    }

    export interface ProviderSummary {
      id: string;
      prefix: string;
      type: string;
      enabled: boolean;
    }
    ```
  - Add `acp?: ACPCapabilities;` to `ModelCapabilities`.
  - Add `acp?: ACPProviderConfig;` to `ProviderConfig`.
  - Add `acp_mode?: string;` to `ModelPrefs`.
- In `web/src/client/api.ts`:
  - Update `listModels()` return type to:
    `{ models: ModelInfo[]; default_roles: LLMRolesConfig; providers?: ProviderSummary[] }`.

### B. Provider Presets & Editor (`web/src/features/settings/ProvidersSection.tsx`)
- Add 4 ACP presets in `LLM_PRESETS`:
  - `AGY ACP`: `{ id: "agy", type: "acp", prefix: "agy", enabled: true, acp: { command: "agy", args: ["acp"], permission_policy: "inherit" } }`
  - `Codex ACP`: `{ id: "codex-acp", type: "acp", prefix: "codex-acp", enabled: true, acp: { command: "codex-acp", permission_policy: "inherit" } }`
  - `Grok ACP`: `{ id: "grok-acp", type: "acp", prefix: "grok-acp", enabled: true, acp: { command: "grok", args: ["agent", "stdio"], permission_policy: "inherit" } }`
  - `ACP (Custom)`: `{ id: "acp", type: "acp", prefix: "acp", enabled: true, acp: { command: "", args: [], permission_policy: "inherit" } }`
- Add `<option value="acp">acp</option>` in the provider Type `<select>` (and ensure switching `type` to `"acp"` initializes `acp: p.acp ?? { permission_policy: "inherit" }`).
- When `p.type === "acp"`, render a structured ACP settings panel instead of the HTTP Base URL / API Key panel:
  - `ACP Command` (`p.acp?.command ?? ""`, placeholder `"agy"` or `"codex-acp"`)
  - `ACP Args (comma-separated)` (`(p.acp?.args ?? []).join(", ")`, placeholder `"acp"` or `"agent, stdio"`)
  - `Working Directory` (`p.acp?.working_directory ?? ""`, placeholder `"Optional default workspace dir"`)
  - `Permission Policy` `<select>` (`""` / `"inherit"` = `"Inherit room/character approval policy"`, `"allow"` = `"Allow tool permissions"`, `"reject"` = `"Reject tool permissions"`)
  - `Fallback Model` (`p.acp?.model ?? ""`, placeholder `"Optional default model ID"`)
  - `Default ACP Mode` (`p.acp?.mode ?? ""`, placeholder `"Optional mode, e.g. default, plan, auto"`)
  - `Init Timeout` (`p.acp?.init_timeout ?? ""`, placeholder `"15s (default)"`)
  - `Environment Variables (KEY=VALUE, one per line)` textarea parsing non-empty `KEY=VALUE` lines into `p.acp.environment` (omitted when empty).

### C. Integrated Provider/Model/Reasoning/ACP Mode Selection (`web/src/features/characters/CharactersView.tsx`, `acpHelpers.ts`)
- Export clean, pure testable helpers in `web/src/features/characters/acpHelpers.ts`:
  - `providerPrefixOfModel(modelId: string): string` (returns substring before `/`, or `""`).
  - `filterModelsByProvider(models: ModelInfo[], providerPrefix: string): ModelInfo[]` (all models if prefix empty, else `m.id.startsWith(prefix + "/")`).
  - `findProviderForModel(modelId: string, providers: ProviderSummary[]): ProviderSummary | undefined`.
  - `isACPModel(modelId: string, models: ModelInfo[], providers: ProviderSummary[]): boolean` (true if discovered model has `capabilities?.acp` OR provider has `type === "acp"`).
  - `acpModeOptions(modelId: string, currentMode: string, models: ModelInfo[]): string[]` (unique union of `discovered?.capabilities?.acp?.available_modes` and non-empty `currentMode`).
- In `CharactersView.tsx`:
  - Store `providers` state (`ProviderSummary[]`) loaded from `client.listModels()`.
  - Add `chatProviderFilter` (`string`) and `acpMode` (`string`) states:
    - On `selectCharacter(c)`: reset `acpMode` to `c?.model_prefs?.acp_mode ?? ""`, and set `chatProviderFilter` to `providerPrefixOfModel(c?.model_prefs?.chat_model ?? "")` only if it matches a known provider (or keep `""` = All providers when empty/unmatched).
    - Also when `loadAll()` populates `providers` while editing an existing character, sync `chatProviderFilter` safely without clobbering user edits.
  - Render `<Label htmlFor="char-chat-provider">Chat Provider Filter</Label>` right above/paired with `Chat Model Override`:
    - `<select id="char-chat-provider">` with `"All providers"` (`""`) + each enabled provider `${p.id} (${p.prefix}/)${p.type === "acp" ? " [ACP]" : ""}`.
    - Changing provider filters `Chat Model Override` options cleanly; if current `chatModel` doesn't belong to the selected provider prefix, clear or pick first model in that provider? Prefer clearing `chatModel` to `""` (or selecting first discovered model of that provider ONLY if unambiguous — actually clearing `chatModel` to `""` OR keeping empty so user picks explicitly is safer, AND calling `reconcileReasoningEffort("", reasoningEffort, models)` + resetting `acpMode` if non-ACP!). Better UX: when user chooses an `acp` (or any specific) provider whose `chatModel` isn't under that prefix: if that provider has discovered models, pre-select the first discovered model of that provider and reconcile `reasoningEffort` for it (or clear if none discovered), so selecting `agy [ACP]` immediately populates its ACP models, Reasoning Effort dropdown, and ACP Mode dropdown! And document/test this in helper/notes cleanly.
  - Update `ReasoningSelect` (`Chat Reasoning Effort`) `modelId`: stays `chatModel || defaultRoles.chat_model || ""` (already picks up per-model `supported_efforts` from `/v1/models`!).
  - When `isACPModel(effectiveChatModel, models, providers)` is true (or `acpMode !== ""`), render:
    - `<Label htmlFor="char-acp-mode">ACP Mode</Label>` `<select id="char-acp-mode">` with `""` (`"Inherit provider default"` or `default_mode`) and `acpModeOptions(...)`, plus an optional custom/text fallback if no modes were discovered (`available_modes` empty).
  - Include `...(acpMode ? { acp_mode: acpMode } : {})` in `builtPrefs` on `saveCharacter()` (and make `hasPrefs` check `|| acpMode`).

### D. Rooms View (`web/src/features/rooms/RoomsView.tsx`) & Settings View (`web/src/features/settings/SettingsView.tsx`)
- In `RoomsView.tsx`:
  - Track `providers` (`ProviderSummary[]`) from `client.listModels()` inside `openEditDialog`.
  - Track `editACPMode` (`string`) populated from `snapDetail.room.model_overrides?.acp_mode ?? ""` and included in `hasModelOverrides` / `modelOverrides` (`acp_mode: editACPMode`).
  - Also pass `directACPMode: directPrefs?.acp_mode` on `editRoomTarget` so effective mode fallback works nicely.
  - When `isACPModel(effectiveRoomChatModel, models, providers) || editACPMode !== ""`, render `<Label htmlFor="edit-room-acp-mode">ACP Mode Override</Label>` `<select>` inside Room Settings dialog.
- In `SettingsView.tsx`:
  - In `Discovered Models`, if `m.capabilities?.acp` exists, render an `<Badge variant="secondary">` showing `ACP` (plus `modes: ...` if `available_modes?.length`).

### E. Tests
- Update `web/src/client/client.test.ts`: test `listModels()` returning `providers` and `capabilities.acp`.
- Create `web/src/features/characters/acpHelpers.test.ts`: test `providerPrefixOfModel`, `filterModelsByProvider`, `findProviderForModel`, `isACPModel`, `acpModeOptions`, and compatibility with `reasoningOptions`/`reconcileReasoningEffort` for AGY/Codex/Grok ACP models.

## 4. Verification
Run in Codex sandbox (we will also run full `typecheck`, `test`, `build` on host):
- `pnpm --dir web typecheck`
- `pnpm --dir web test` (remember if Vite config hits sandbox esbuild restriction, verify via Vitest native runner or report accurately)

## 5. Reporting (`docs/handoff/result.md`)
- Max 3 bullets summarizing the frontend ACP changes.
- Typecheck & test Pass/Fail status.
- Any notes or caveats.
