# Frontend ACP handoff

- Added AGY, Codex, Grok, and custom ACP presets with a settings panel for command, arguments, environment, workspace, permission policy, model, mode, and timeout.
- Added chat provider filtering and ACP mode overrides to character and room settings. Changing providers keeps a matching model, selects the first discovered model, or clears the override when neither is available. Reasoning effort follows the effective model, and direct rooms can inherit the character’s ACP mode.
- Added provider summaries and ACP capability metadata to the client, ACP mode badges to Discovered Models, and tests for catalog parsing, room override serialization, and model selection.

**Typecheck passed** with `pnpm --dir web typecheck`.

**Vitest passed.** 50 tests in 9 files. The default `pnpm --dir web test` command stopped at esbuild config loading because the sandbox denied directory access. The full suite passed with `pnpm --dir web test --configLoader native` and `NODE_OPTIONS=--import=data:text/javascript,globalThis.__dirname%3Dprocess.cwd()`.
