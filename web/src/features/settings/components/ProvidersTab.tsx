import { useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import type {
  ACPPermissionPolicy,
  ACPProviderConfig,
  ConfigView,
  DecisionModelConfig,
  DecisionModelInfo,
  DecisionProviderConfig,
  ProviderConfig,
} from "@/client/types";
import { ModelSelect } from "@/components/app/ModelSelect";
import { GlassButton } from "@/components/liquid-glass";
import { Switch } from "@/components/liquid-glass/controls/Switch";
import { parseACPEnvironment, parseIntOpt, uniqueId } from "../settingsHelpers";
import {
  INNER_PANEL_CLASS,
  INPUT_CLASS,
  LABEL_CLASS,
  PILL_MUTED_CLASS,
  SECTION_CARD_CLASS,
  SELECT_CLASS,
  TEXTAREA_CLASS,
} from "./settingsStyles";

const LLM_PRESETS: Array<{ label: string; build: (n: number) => ProviderConfig }> = [
  {
    label: "OpenAI",
    build: () => ({
      id: "openai",
      type: "openai-compatible",
      kind: "openai",
      prefix: "openai",
      enabled: true,
      base_url: "https://api.openai.com/v1",
      api_key_env: "OPENAI_API_KEY",
    }),
  },
  {
    label: "OpenRouter",
    build: () => ({
      id: "openrouter",
      type: "openrouter",
      prefix: "openrouter",
      enabled: true,
      base_url: "https://openrouter.ai/api/v1",
      api_key_env: "OPENROUTER_API_KEY",
    }),
  },
  {
    label: "DeepInfra",
    build: () => ({
      id: "deepinfra",
      type: "openai-compatible",
      kind: "openai",
      prefix: "deepinfra",
      enabled: true,
      base_url: "https://api.deepinfra.com/v1/openai",
      api_key_env: "DEEPINFRA_API_KEY",
    }),
  },
  {
    label: "Google AI Studio",
    build: () => ({
      id: "google",
      type: "gemini",
      prefix: "google",
      enabled: true,
      base_url: "https://generativelanguage.googleapis.com/v1beta",
      api_key_env: "GEMINI_API_KEY",
    }),
  },
  {
    label: "Anthropic",
    build: () => ({
      id: "anthropic",
      type: "anthropic",
      prefix: "anthropic",
      enabled: true,
      base_url: "https://api.anthropic.com",
      api_key_env: "ANTHROPIC_API_KEY",
    }),
  },
  {
    label: "xAI / Grok",
    build: () => ({
      id: "grok",
      type: "grok",
      prefix: "grok",
      enabled: true,
      base_url: "https://api.x.ai/v1",
      api_key_env: "XAI_API_KEY",
    }),
  },
  {
    label: "Codex App Server",
    build: () => ({
      id: "codex",
      type: "codex",
      prefix: "codex",
      enabled: true,
      codex: {},
    }),
  },
  {
    label: "AGY ACP",
    build: () => ({
      id: "agy",
      type: "acp",
      prefix: "agy",
      enabled: true,
      acp: { command: "agy", args: ["acp"], permission_policy: "inherit" },
    }),
  },
  {
    label: "Codex ACP",
    build: () => ({
      id: "codex-acp",
      type: "acp",
      prefix: "codex-acp",
      enabled: true,
      acp: {
        command: "npx",
        args: ["-y", "@agentclientprotocol/codex-acp"],
        permission_policy: "inherit",
        init_timeout: "60s",
      },
    }),
  },
  {
    label: "Grok ACP",
    build: () => ({
      id: "grok-acp",
      type: "acp",
      prefix: "grok-acp",
      enabled: true,
      acp: { command: "grok", args: ["agent", "stdio"], permission_policy: "inherit" },
    }),
  },
  {
    label: "ACP (Custom)",
    build: () => ({
      id: "acp",
      type: "acp",
      prefix: "acp",
      enabled: true,
      acp: { command: "", args: [], permission_policy: "inherit" },
    }),
  },
  {
    label: "Custom",
    build: (n) => ({
      id: `provider-${n}`,
      type: "openai-compatible",
      prefix: `p${n}`,
      enabled: true,
      base_url: "http://127.0.0.1:11434/v1",
    }),
  },
];

const DECISION_PRESETS: Array<{ label: string; build: (n: number) => DecisionProviderConfig }> = [
  {
    label: "OpenAI",
    build: () => ({
      id: "openai",
      label: "OpenAI Decisions",
      protocol: "openai",
      base_url: "https://api.openai.com/v1",
      api_key_env: "OPENAI_API_KEY",
    }),
  },
  {
    label: "Google Gemini",
    build: () => ({
      id: "gemini",
      label: "Gemini Decisions",
      protocol: "gemini",
      base_url: "https://generativelanguage.googleapis.com/v1beta",
      api_key_env: "GEMINI_API_KEY",
    }),
  },
  {
    label: "JEV / System One",
    build: () => ({
      id: "jev",
      label: "System One",
      protocol: "jev",
      base_url: "https://system-one.dev/v1",
      api_key_env: "SYSTEM_ONE_API_KEY",
    }),
  },
  {
    label: "Custom",
    build: (n) => ({
      id: `decisions-${n}`,
      label: `Custom Decisions ${n}`,
      protocol: "openai",
      base_url: "http://127.0.0.1:8080/v1",
    }),
  },
];

function ACPProviderSettings({
  id,
  acp,
  onChange,
}: {
  id: string;
  acp?: ACPProviderConfig;
  onChange: (patch: Partial<ACPProviderConfig>) => void;
}) {
  const [argsDraft, setArgsDraft] = useState<string | null>(null);
  const [envDraft, setEnvDraft] = useState<string | null>(null);
  const environment = Object.entries(acp?.environment ?? {})
    .map(([key, value]) => `${key}=${value}`)
    .join("\n");

  return (
    <div className="grid gap-3 md:grid-cols-2">
      <div className="space-y-1">
        <label htmlFor={`${id}-command`} className={LABEL_CLASS}>
          ACP Command
        </label>
        <input
          id={`${id}-command`}
          className={INPUT_CLASS}
          value={acp?.command ?? ""}
          placeholder="agy"
          onChange={(e) => onChange({ command: e.target.value || undefined })}
        />
      </div>
      <div className="space-y-1">
        <label htmlFor={`${id}-args`} className={LABEL_CLASS}>
          ACP Args (comma-separated)
        </label>
        <input
          id={`${id}-args`}
          className={INPUT_CLASS}
          value={argsDraft ?? (acp?.args ?? []).join(", ")}
          placeholder="agent, stdio"
          onChange={(e) => {
            const raw = e.target.value;
            setArgsDraft(raw);
            onChange({ args: raw.split(",").map((arg) => arg.trim()).filter(Boolean) });
          }}
          onBlur={() => setArgsDraft(null)}
        />
      </div>
      <div className="space-y-1">
        <label htmlFor={`${id}-workdir`} className={LABEL_CLASS}>
          Working Directory
        </label>
        <input
          id={`${id}-workdir`}
          className={INPUT_CLASS}
          value={acp?.working_directory ?? ""}
          placeholder="Optional default workspace dir"
          onChange={(e) => onChange({ working_directory: e.target.value || undefined })}
        />
      </div>
      <div className="space-y-1">
        <label htmlFor={`${id}-policy`} className={LABEL_CLASS}>
          Permission Policy
        </label>
        <select
          id={`${id}-policy`}
          className={SELECT_CLASS}
          value={acp?.permission_policy || "inherit"}
          onChange={(e) => onChange({ permission_policy: e.target.value as ACPPermissionPolicy })}
        >
          <option value="inherit">Inherit room/character approval policy</option>
          <option value="allow">Allow tool permissions</option>
          <option value="reject">Reject tool permissions</option>
        </select>
      </div>
      <div className="space-y-1">
        <label htmlFor={`${id}-model`} className={LABEL_CLASS}>
          Fallback Model
        </label>
        <input
          id={`${id}-model`}
          className={INPUT_CLASS}
          value={acp?.model ?? ""}
          placeholder="Optional default model ID"
          onChange={(e) => onChange({ model: e.target.value || undefined })}
        />
      </div>
      <div className="space-y-1">
        <label htmlFor={`${id}-mode`} className={LABEL_CLASS}>
          Default ACP Mode
        </label>
        <input
          id={`${id}-mode`}
          className={INPUT_CLASS}
          value={acp?.mode ?? ""}
          placeholder="Optional mode, e.g. default, plan, auto"
          onChange={(e) => onChange({ mode: e.target.value || undefined })}
        />
      </div>
      <div className="space-y-1">
        <label htmlFor={`${id}-timeout`} className={LABEL_CLASS}>
          Init Timeout
        </label>
        <input
          id={`${id}-timeout`}
          className={INPUT_CLASS}
          value={acp?.init_timeout ?? ""}
          placeholder="15s (default)"
          onChange={(e) => onChange({ init_timeout: e.target.value || undefined })}
        />
      </div>
      <div className="space-y-1 md:col-span-2">
        <label htmlFor={`${id}-env`} className={LABEL_CLASS}>
          Environment Variables (KEY=VALUE, one per line)
        </label>
        <textarea
          id={`${id}-env`}
          className={`${TEXTAREA_CLASS} min-h-[76px]`}
          value={envDraft ?? environment}
          onChange={(e) => {
            const raw = e.target.value;
            setEnvDraft(raw);
            onChange({ environment: parseACPEnvironment(raw) });
          }}
          onBlur={() => setEnvDraft(null)}
        />
      </div>
    </div>
  );
}

export function ProvidersTab({
  cfg,
  decisionModels = [],
  onChange,
}: {
  cfg: ConfigView;
  decisionModels?: DecisionModelInfo[];
  onChange: (next: ConfigView) => void;
}) {
  const providers = cfg.llm.providers ?? [];
  const decProviders = cfg.decisions.providers ?? [];
  const decModels = cfg.decisions.models ?? [];

  const addPresetProvider = (presetBuild: (n: number) => ProviderConfig) => {
    const template = presetBuild(providers.length + 1);
    const id = uniqueId(
      template.id,
      providers.map((p) => p.id),
    );
    const prefix = uniqueId(
      template.prefix,
      providers.map((p) => p.prefix),
    );
    onChange({
      ...cfg,
      llm: { ...cfg.llm, providers: [...providers, { ...template, id, prefix }] },
    });
  };

  const updateProvider = (idx: number, patch: Partial<ProviderConfig>) => {
    const next = [...providers];
    next[idx] = { ...next[idx], ...patch };
    onChange({ ...cfg, llm: { ...cfg.llm, providers: next } });
  };

  const removeProvider = (idx: number) => {
    onChange({
      ...cfg,
      llm: { ...cfg.llm, providers: providers.filter((_, i) => i !== idx) },
    });
  };

  const addDecisionPreset = (presetBuild: (n: number) => DecisionProviderConfig) => {
    const template = presetBuild(decProviders.length + 1);
    const id = uniqueId(
      template.id,
      decProviders.map((p) => p.id),
    );
    onChange({
      ...cfg,
      decisions: { ...cfg.decisions, providers: [...decProviders, { ...template, id }] },
    });
  };

  const updateDecisionProvider = (idx: number, patch: Partial<DecisionProviderConfig>) => {
    const next = [...decProviders];
    next[idx] = { ...next[idx], ...patch };
    onChange({ ...cfg, decisions: { ...cfg.decisions, providers: next } });
  };

  const addDecisionModel = () => {
    const pid = decProviders[0]?.id ?? "";
    const id = uniqueId(
      "decision-alias",
      decModels.map((m) => m.id),
    );
    const firstDiscovered = decisionModels.find((dm) => dm.provider_id === pid);
    const next: DecisionModelConfig = {
      id,
      label: id,
      provider_id: pid,
      model: firstDiscovered?.model ?? "",
    };
    onChange({
      ...cfg,
      decisions: { ...cfg.decisions, models: [...decModels, next] },
    });
  };

  const updateDecisionModel = (idx: number, patch: Partial<DecisionModelConfig>) => {
    const next = [...decModels];
    next[idx] = { ...next[idx], ...patch };
    onChange({ ...cfg, decisions: { ...cfg.decisions, models: next } });
  };

  return (
    <div className="space-y-5">
      {/* LLM Providers */}
      <section className={SECTION_CARD_CLASS}>
        <div className="space-y-2">
          <div>
            <h2 className="text-base font-semibold text-foreground">
              LLM Providers ({providers.length})
            </h2>
            <p className="mt-0.5 text-xs text-muted-foreground">
              Configure LLM providers and save to reload models. Set HTTP API keys through their environment variable names.
            </p>
          </div>
          <div className="flex flex-wrap gap-1.5 pt-1">
            {LLM_PRESETS.map((preset) => (
              <GlassButton
                key={preset.label}
                type="button"
                size="sm"
                icon={<Plus aria-hidden="true" />}
                iconPosition="start"
                onClick={() => addPresetProvider(preset.build)}
              >
                {preset.label}
              </GlassButton>
            ))}
          </div>
        </div>

        <div className="space-y-3">
          {providers.length === 0 ? (
            <div className="rounded-xl border border-dashed border-border p-4 text-xs text-muted-foreground">
              No LLM providers configured yet. Click any preset above to add one.
            </div>
          ) : (
            providers.map((p, idx) => (
              <div key={idx} className={INNER_PANEL_CLASS}>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <span className={PILL_MUTED_CLASS}>{p.type}</span>
                    <span className="text-sm font-medium text-foreground">
                      {p.id || `Provider ${idx + 1}`}
                    </span>
                  </div>
                  <div className="flex items-center gap-3">
                    <Switch
                      size="sm"
                      label="Enabled"
                      checked={p.enabled}
                      onChange={(checked) => updateProvider(idx, { enabled: checked })}
                    />
                    <GlassButton
                      type="button"
                      size="sm"
                      aria-label={`Remove provider ${p.id || idx + 1}`}
                      title="Remove provider"
                      className="h-8 w-8 px-0 text-destructive"
                      onClick={() => removeProvider(idx)}
                    >
                      <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                    </GlassButton>
                  </div>
                </div>

                <div className="grid gap-3 md:grid-cols-4">
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>ID</label>
                    <input
                      className={INPUT_CLASS}
                      value={p.id}
                      onChange={(e) => updateProvider(idx, { id: e.target.value })}
                    />
                  </div>
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Type</label>
                    <select
                      className={SELECT_CLASS}
                      value={p.type}
                      onChange={(e) => {
                        const type = e.target.value;
                        updateProvider(
                          idx,
                          type === "acp"
                            ? { type, kind: undefined, acp: p.acp ?? { permission_policy: "inherit" } }
                            : { type },
                        );
                      }}
                    >
                      <option value="openai-compatible">openai-compatible</option>
                      <option value="openrouter">openrouter</option>
                      <option value="anthropic">anthropic</option>
                      <option value="gemini">gemini</option>
                      <option value="grok">grok</option>
                      <option value="codex">codex</option>
                      <option value="chatgpt">chatgpt</option>
                      <option value="acp">acp</option>
                    </select>
                  </div>
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Model Prefix</label>
                    <input
                      className={INPUT_CLASS}
                      value={p.prefix}
                      onChange={(e) => updateProvider(idx, { prefix: e.target.value })}
                      placeholder="openai"
                    />
                  </div>
                  {p.type === "openai-compatible" && (
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>Dialect Kind</label>
                      <select
                        className={SELECT_CLASS}
                        value={p.kind ?? ""}
                        onChange={(e) =>
                          updateProvider(idx, { kind: e.target.value || undefined })
                        }
                      >
                        <option value="">auto-detect</option>
                        <option value="openai">openai</option>
                        <option value="generic">generic (no prompt_cache_key)</option>
                        <option value="openrouter">openrouter</option>
                        <option value="grok">grok</option>
                      </select>
                    </div>
                  )}
                </div>

                {p.type === "acp" ? (
                  <ACPProviderSettings
                    id={`provider-${idx}-acp`}
                    acp={p.acp}
                    onChange={(patch) => updateProvider(idx, { acp: { ...p.acp, ...patch } })}
                  />
                ) : p.type === "codex" ? (
                  <div className="grid gap-3 md:grid-cols-2">
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>Codex Command</label>
                      <input
                        className={INPUT_CLASS}
                        value={p.codex?.command ?? ""}
                        placeholder="codex (default)"
                        onChange={(e) =>
                          updateProvider(idx, {
                            codex: { ...p.codex, command: e.target.value || undefined },
                          })
                        }
                      />
                    </div>
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>Codex Args (comma-separated)</label>
                      <input
                        className={INPUT_CLASS}
                        value={(p.codex?.args ?? []).join(", ")}
                        placeholder="app-server, --listen, stdio:// (default)"
                        onChange={(e) => {
                          const args = e.target.value
                            .split(",")
                            .map((s) => s.trim())
                            .filter(Boolean);
                          updateProvider(idx, {
                            codex: { ...p.codex, args: args.length > 0 ? args : undefined },
                          });
                        }}
                      />
                    </div>
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>Working Directory</label>
                      <input
                        className={INPUT_CLASS}
                        value={p.codex?.working_directory ?? ""}
                        placeholder="Optional workspace dir"
                        onChange={(e) =>
                          updateProvider(idx, {
                            codex: {
                              ...p.codex,
                              working_directory: e.target.value || undefined,
                            },
                          })
                        }
                      />
                    </div>
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>Fallback Model</label>
                      <input
                        className={INPUT_CLASS}
                        value={p.codex?.model ?? ""}
                        placeholder="Optional model"
                        onChange={(e) =>
                          updateProvider(idx, {
                            codex: { ...p.codex, model: e.target.value || undefined },
                          })
                        }
                      />
                    </div>
                  </div>
                ) : p.type === "chatgpt" ? (
                  <div className="grid gap-3 md:grid-cols-3">
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>App ID</label>
                      <input
                        className={INPUT_CLASS}
                        value={p.chatgpt?.app_id ?? ""}
                        onChange={(e) =>
                          updateProvider(idx, {
                            chatgpt: { ...p.chatgpt, app_id: e.target.value || undefined },
                          })
                        }
                      />
                    </div>
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>App Name</label>
                      <input
                        className={INPUT_CLASS}
                        value={p.chatgpt?.app_name ?? ""}
                        onChange={(e) =>
                          updateProvider(idx, {
                            chatgpt: { ...p.chatgpt, app_name: e.target.value || undefined },
                          })
                        }
                      />
                    </div>
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>Auth State Directory</label>
                      <input
                        className={INPUT_CLASS}
                        value={p.chatgpt?.directory ?? ""}
                        onChange={(e) =>
                          updateProvider(idx, {
                            chatgpt: { ...p.chatgpt, directory: e.target.value || undefined },
                          })
                        }
                      />
                    </div>
                  </div>
                ) : (
                  <div className="grid gap-3 md:grid-cols-3">
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>Base URL</label>
                      <input
                        className={INPUT_CLASS}
                        value={p.base_url ?? ""}
                        onChange={(e) =>
                          updateProvider(idx, { base_url: e.target.value || undefined })
                        }
                        placeholder="https://api.openai.com/v1"
                      />
                    </div>
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>API Key Env Var</label>
                      <input
                        className={INPUT_CLASS}
                        value={p.api_key_env ?? ""}
                        onChange={(e) =>
                          updateProvider(idx, { api_key_env: e.target.value || undefined })
                        }
                        placeholder="OPENAI_API_KEY"
                      />
                    </div>
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>Explicit Models (comma-separated)</label>
                      <input
                        className={INPUT_CLASS}
                        value={(p.models ?? []).join(", ")}
                        onChange={(e) => {
                          const list = e.target.value
                            .split(",")
                            .map((s) => s.trim())
                            .filter(Boolean);
                          updateProvider(idx, { models: list.length > 0 ? list : undefined });
                        }}
                        placeholder="Optional static model IDs"
                      />
                    </div>
                  </div>
                )}

                <div className="grid gap-3 md:grid-cols-2">
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Model Filter Regex (Go regex)</label>
                    <input
                      className={INPUT_CLASS}
                      value={p.model_filter_regex ?? ""}
                      onChange={(e) =>
                        updateProvider(idx, {
                          model_filter_regex: e.target.value || undefined,
                        })
                      }
                      placeholder="All models · e.g. ^(gpt-4|claude|deepseek)"
                    />
                  </div>
                </div>
              </div>
            ))
          )}
        </div>
      </section>

      {/* Decisions Providers & Models */}
      <section className={SECTION_CARD_CLASS}>
        <div className="space-y-2">
          <div>
            <h2 className="text-base font-semibold text-foreground">Decisions Providers &amp; Models</h2>
            <p className="mt-0.5 text-xs text-muted-foreground">
              Models are discovered automatically from each Decisions provider and filtered by its{" "}
              <code>model_filter_regex</code> (e.g. OpenAI, Gemini <code>createDecision</code>, or System One). Static aliases below are optional.
            </p>
          </div>
          <div className="flex flex-wrap gap-1.5 pt-1">
            {DECISION_PRESETS.map((preset) => (
              <GlassButton
                key={preset.label}
                type="button"
                size="sm"
                icon={<Plus aria-hidden="true" />}
                iconPosition="start"
                onClick={() => addDecisionPreset(preset.build)}
              >
                {preset.label}
              </GlassButton>
            ))}
          </div>
        </div>

        <div className="space-y-2.5">
          <span className="text-xs font-semibold text-muted-foreground">
            Decisions Providers ({decProviders.length})
          </span>
          {decProviders.length === 0 ? (
            <div className="rounded-xl border border-dashed border-border p-4 text-xs text-muted-foreground">
              No Decisions providers configured yet. Click any preset above to add one.
            </div>
          ) : (
            decProviders.map((dp, idx) => (
              <div key={idx} className={INNER_PANEL_CLASS}>
                <div className="grid gap-2.5 md:grid-cols-5 items-end">
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>ID</label>
                    <input
                      className={INPUT_CLASS}
                      value={dp.id}
                      onChange={(e) => updateDecisionProvider(idx, { id: e.target.value })}
                    />
                  </div>
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Protocol</label>
                    <select
                      className={SELECT_CLASS}
                      value={dp.protocol}
                      onChange={(e) =>
                        updateDecisionProvider(idx, {
                          protocol: e.target.value as "openai" | "jev" | "gemini",
                        })
                      }
                    >
                      <option value="openai">openai</option>
                      <option value="jev">jev</option>
                      <option value="gemini">gemini</option>
                    </select>
                  </div>
                  <div className="space-y-1 md:col-span-2">
                    <label className={LABEL_CLASS}>Base URL</label>
                    <input
                      className={INPUT_CLASS}
                      value={dp.base_url}
                      onChange={(e) => updateDecisionProvider(idx, { base_url: e.target.value })}
                    />
                  </div>
                  <div className="flex justify-end">
                    <GlassButton
                      type="button"
                      size="sm"
                      aria-label={`Remove decisions provider ${dp.id || idx + 1}`}
                      className="h-8 w-8 px-0 text-destructive"
                      onClick={() =>
                        onChange({
                          ...cfg,
                          decisions: {
                            ...cfg.decisions,
                            providers: decProviders.filter((_, i) => i !== idx),
                          },
                        })
                      }
                    >
                      <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                    </GlassButton>
                  </div>
                </div>

                <div className="grid gap-2.5 md:grid-cols-4">
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Label</label>
                    <input
                      className={INPUT_CLASS}
                      value={dp.label ?? ""}
                      onChange={(e) =>
                        updateDecisionProvider(idx, { label: e.target.value || undefined })
                      }
                    />
                  </div>
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>API Key Env Var</label>
                    <input
                      className={INPUT_CLASS}
                      value={dp.api_key_env ?? ""}
                      onChange={(e) =>
                        updateDecisionProvider(idx, { api_key_env: e.target.value || undefined })
                      }
                    />
                  </div>
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Model Filter Regex (Go regex)</label>
                    <input
                      className={INPUT_CLASS}
                      value={dp.model_filter_regex ?? ""}
                      onChange={(e) =>
                        updateDecisionProvider(idx, {
                          model_filter_regex: e.target.value || undefined,
                        })
                      }
                      placeholder="All models · e.g. ^(gpt-4\.1-mini|gemini-2\.5)"
                    />
                  </div>
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Timeout (ms)</label>
                    <input
                      type="number"
                      min={0}
                      className={INPUT_CLASS}
                      value={dp.timeout_ms ?? ""}
                      onChange={(e) =>
                        updateDecisionProvider(idx, { timeout_ms: parseIntOpt(e.target.value) })
                      }
                    />
                  </div>
                </div>
              </div>
            ))
          )}
        </div>

        <div className="space-y-2.5 border-t border-border/70 pt-4">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-semibold text-muted-foreground">
              Static Model Aliases (Optional · {decModels.length})
            </span>
            <GlassButton
              type="button"
              size="sm"
              icon={<Plus aria-hidden="true" />}
              iconPosition="start"
              onClick={addDecisionModel}
            >
              Add Alias
            </GlassButton>
          </div>
          {decModels.length === 0 ? (
            <p className="text-xs text-muted-foreground">
              No static aliases needed — discovered models appear as{" "}
              <code>&lt;provider_id&gt;/&lt;model&gt;</code> automatically after Save or Refresh Models.
            </p>
          ) : (
            decModels.map((dm, idx) => {
              const discoveredForProvider = decisionModels
                .filter((d) => d.provider_id === dm.provider_id)
                .map((d) => ({
                  id: d.model,
                  label: d.label && d.label !== d.model ? `${d.label} (${d.model})` : d.model,
                }));
              return (
                <div
                  key={idx}
                  className="grid gap-2.5 md:grid-cols-5 items-end rounded-xl border border-border/80 bg-background/85 p-3"
                >
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Model Entry ID</label>
                    <input
                      className={INPUT_CLASS}
                      value={dm.id}
                      onChange={(e) => updateDecisionModel(idx, { id: e.target.value })}
                    />
                  </div>
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Provider</label>
                    <select
                      className={SELECT_CLASS}
                      value={dm.provider_id}
                      onChange={(e) => updateDecisionModel(idx, { provider_id: e.target.value })}
                    >
                      <option value="">Select provider…</option>
                      {decProviders.map((dp, dpIdx) => (
                        <option key={dpIdx} value={dp.id}>
                          {dp.id || `Provider ${dpIdx + 1}`} ({dp.protocol})
                        </option>
                      ))}
                    </select>
                  </div>
                  <div className="space-y-1">
                    <label htmlFor={`decision-upstream-${idx}`} className={LABEL_CLASS}>Upstream Model Name</label>
                    <ModelSelect
                      id={`decision-upstream-${idx}`}
                      value={dm.model}
                      options={discoveredForProvider}
                      emptyLabel="— Select model —"
                      customPlaceholder="gpt-4.1-mini"
                      onChange={(v) => updateDecisionModel(idx, { model: v })}
                    />
                  </div>
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Context Window</label>
                    <input
                      type="number"
                      min={0}
                      className={INPUT_CLASS}
                      value={dm.context_window ?? ""}
                      onChange={(e) =>
                        updateDecisionModel(idx, { context_window: parseIntOpt(e.target.value) })
                      }
                    />
                  </div>
                  <div className="flex justify-end">
                    <GlassButton
                      type="button"
                      size="sm"
                      aria-label={`Remove decision alias ${dm.id || idx + 1}`}
                      className="h-8 w-8 px-0 text-destructive"
                      onClick={() =>
                        onChange({
                          ...cfg,
                          decisions: {
                            ...cfg.decisions,
                            models: decModels.filter((_, i) => i !== idx),
                          },
                        })
                      }
                    >
                      <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                    </GlassButton>
                  </div>
                </div>
              );
            })
          )}
        </div>
      </section>
    </div>
  );
}
