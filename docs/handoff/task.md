# Consult: Desktop Mobile Web Hosting & Boot Autostart Sync Review

## 1. Context & Relevant Files
- Config schema & validation:
  - `pkg/app/config/config.go`
  - `pkg/app/config/config_test.go`
- Core server & hot-reloadable Mobile Web listener:
  - `pkg/app/mobile_web.go`
  - `pkg/app/http.go`
  - `pkg/app/app.go`
  - `pkg/app/mobile_web_test.go`
- Desktop autostart & tray sync:
  - `desktop/main.go`
  - `desktop/shell_test.go`
- Frontend detection & Settings UI:
  - `web/src/lib/mobile.ts`
  - `web/src/client/types.ts`
  - `web/src/features/settings/SettingsView.tsx`
  - `web/src/features/settings/StorageAndToolsSection.tsx`

## 2. Specific Questions
1. Are there any locking, race condition, or lifecycle issues between `App.StartAsync`, `App.Close`, `reconcileMobileWeb`, `SetStartAtLogin`, and `fsnotify` / `PUT /api/v1/config` hot-reload?
2. Does `MobileHandler()` expose any unintended write/admin/config surface, or omit any route/UI behavior required for Rooms-only mobile usage?
3. Are there any edge cases in `desktopAutostartSync` (`SyncFromConfig` / `SetManual` / tray tooltip updates / Wails thread safety) or `StorageAndToolsSection.tsx` (port editing, autosave stale UI, `start_at_login` UX)?

## 3. Output Rules (`docs/handoff/result.md`)
- STRICTLY READ-ONLY: Do NOT edit code files.
- Provide concise bullet points: (1) Risks/Flaws, (2) Alternative Approaches, (3) Actionable Recommendations.
