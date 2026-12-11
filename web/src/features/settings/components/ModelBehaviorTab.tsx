import { useState } from "react";
import { Search } from "lucide-react";
import type {
  ConfigView,
  ModelBehaviorConfig,
  ModelCapabilities,
  ModelInfo,
  ModelMetadataConfig,
} from "@/client/types";
import { GlassButton } from "@/components/liquid-glass";
import { Checkbox } from "@/components/liquid-glass/controls/Checkbox";
import { Switch } from "@/components/liquid-glass/controls/Switch";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import {
  cleanBehavior,
  cleanMetadata,
  cleanSampling,
  findOwningProvider,
  parseFloatOpt,
  parseIntOpt,
  SAMPLING_FIELDS,
} from "../settingsHelpers";
import {
  INNER_PANEL_CLASS,
  INPUT_CLASS,
  LABEL_CLASS,
  PILL_MUTED_CLASS,
  SECTION_CARD_CLASS,
  SELECT_CLASS,
} from "./settingsStyles";

export function ModelBehaviorTab({
  cfg,
  models,
  onChange,
}: {
  cfg: ConfigView;
  models: ModelInfo[];
  onChange: (next: ConfigView) => void;
}) {
  const [filter, setFilter] = useState("");
  const providers = cfg.llm.providers ?? [];
  const behaviors = cfg.llm.model_behaviors ?? {};

  const discoveredMap = new Map<string, ModelInfo>();
  for (const m of models) {
    discoveredMap.set(m.id, m);
  }
  const allIds = new Set<string>(models.map((m) => m.id));
  for (const p of providers) {
    const prefix = p.prefix || p.id;
    if (!prefix) continue;
    for (const upstream of Object.keys(p.model_metadata ?? {})) {
      allIds.add(`${prefix}/${upstream}`);
    }
  }
  for (const id of Object.keys(behaviors)) {
    allIds.add(id);
  }

  const normalizedFilter = filter.trim().toLowerCase();
  const visibleIds = Array.from(allIds).filter((id) =>
    normalizedFilter === "" ? true : id.toLowerCase().includes(normalizedFilter),
  );

  const updateMetadata = (
    prefixedId: string,
    updater: (cur: ModelMetadataConfig) => ModelMetadataConfig,
  ) => {
    const owner = findOwningProvider(prefixedId, providers);
    if (!owner) return;
    const provider = providers[owner.providerIndex];
    const currentMap = provider.model_metadata ?? {};
    const cur = currentMap[owner.upstreamId] ?? {};
    const updated = cleanMetadata(updater(cur));
    const nextMap = { ...currentMap };
    if (updated) {
      nextMap[owner.upstreamId] = updated;
    } else {
      delete nextMap[owner.upstreamId];
    }
    const nextProviders = [...providers];
    nextProviders[owner.providerIndex] = {
      ...provider,
      model_metadata: Object.keys(nextMap).length > 0 ? nextMap : undefined,
    };
    onChange({
      ...cfg,
      llm: { ...cfg.llm, providers: nextProviders },
    });
  };

  const updateBehavior = (
    prefixedId: string,
    updater: (cur: ModelBehaviorConfig) => ModelBehaviorConfig,
  ) => {
    const cur = behaviors[prefixedId] ?? {};
    const updated = cleanBehavior(updater(cur));
    const nextBehaviors = { ...behaviors };
    if (updated) {
      nextBehaviors[prefixedId] = updated;
    } else {
      delete nextBehaviors[prefixedId];
    }
    onChange({
      ...cfg,
      llm: {
        ...cfg.llm,
        model_behaviors: Object.keys(nextBehaviors).length > 0 ? nextBehaviors : undefined,
      },
    });
  };

  return (
    <section className={SECTION_CARD_CLASS}>
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h2 className="text-base font-semibold text-foreground">
            Model Behavior &amp; Metadata Overrides ({visibleIds.length})
          </h2>
          <p className="mt-0.5 text-xs text-muted-foreground">
            Override missing or inaccurate upstream <code>context_length</code>,{" "}
            <code>max_output_tokens</code>, reasoning capabilities, output limits, legacy{" "}
            <code>max_tokens</code> field, finish-reason handling, and sampling defaults per model.
          </p>
        </div>
        <GlassInput
          size="sm"
          start={<Search className="h-3.5 w-3.5" aria-hidden="true" />}
          placeholder="Filter models…"
          value={filter}
          onValueChange={setFilter}
          aria-label="Filter model behavior entries"
          className="w-60"
        />
      </div>

      {visibleIds.length === 0 ? (
        <div className="rounded-xl border border-dashed border-border p-4 text-xs text-muted-foreground">
          {allIds.size === 0
            ? "No models discovered yet. Enable an LLM provider in the Providers tab and save/refresh models."
            : "No models match your filter."}
        </div>
      ) : (
        <div className="space-y-4">
          {visibleIds.map((prefixedId) => {
            const owner = findOwningProvider(prefixedId, providers);
            const meta: ModelMetadataConfig = owner
              ? providers[owner.providerIndex].model_metadata?.[owner.upstreamId] ?? {}
              : {};
            const live = discoveredMap.get(prefixedId);
            const beh = behaviors[prefixedId] ?? {};
            const rc = meta.capabilities?.reasoning;
            const control = rc?.control ?? "";

            const setReasoningControl = (nextControl: string) => {
              updateMetadata(prefixedId, (cur) => {
                const caps: ModelCapabilities = { ...(cur.capabilities ?? {}) };
                if (!nextControl) {
                  delete caps.reasoning;
                  return { ...cur, capabilities: caps };
                }
                if (nextControl === "effort") {
                  const prev = caps.reasoning;
                  const efforts = prev?.supported_efforts?.length
                    ? prev.supported_efforts
                    : undefined;
                  const def =
                    prev?.default_effort && (!efforts || efforts.includes(prev.default_effort))
                      ? prev.default_effort
                      : undefined;
                  caps.reasoning = {
                    supported: true,
                    control: "effort",
                    ...(efforts ? { supported_efforts: efforts } : {}),
                    ...(def ? { default_effort: def } : {}),
                    ...(prev?.mandatory ? { mandatory: true } : {}),
                  };
                } else if (nextControl === "token_budget") {
                  caps.reasoning = {
                    supported: true,
                    control: "token_budget",
                    supports_max_tokens: true,
                  };
                } else {
                  caps.reasoning = {
                    supported: true,
                    control: nextControl,
                  };
                }
                return { ...cur, capabilities: caps };
              });
            };

            return (
              <div key={prefixedId} className={INNER_PANEL_CLASS}>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <div className="font-mono text-sm font-semibold text-foreground">{prefixedId}</div>
                    <div className="text-xs text-muted-foreground">
                      {live?.context_length
                        ? `Effective context: ${live.context_length.toLocaleString()}`
                        : "Effective context: 32,768 (fallback — no upstream context_length advertised)"}
                      {live?.max_output_tokens
                        ? ` · Max output: ${live.max_output_tokens.toLocaleString()}`
                        : ""}
                    </div>
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {Object.keys(meta).length > 0 && (
                      <span className={PILL_MUTED_CLASS}>metadata override</span>
                    )}
                    {Object.keys(beh).length > 0 && (
                      <span className={PILL_MUTED_CLASS}>behavior override</span>
                    )}
                  </div>
                </div>

                {/* Provider ModelMetadata overrides */}
                <div className="grid gap-3 md:grid-cols-4">
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Context Length Override</label>
                    <input
                      type="number"
                      min={0}
                      disabled={!owner}
                      className={INPUT_CLASS}
                      value={meta.context_length ?? ""}
                      placeholder={
                        live?.context_length ? String(live.context_length) : "e.g. 131072"
                      }
                      onChange={(e) =>
                        updateMetadata(prefixedId, (cur) => ({
                          ...cur,
                          context_length: parseIntOpt(e.target.value),
                        }))
                      }
                    />
                  </div>
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Max Output Metadata</label>
                    <input
                      type="number"
                      min={0}
                      disabled={!owner}
                      className={INPUT_CLASS}
                      value={meta.max_output_tokens ?? ""}
                      placeholder={
                        live?.max_output_tokens ? String(live.max_output_tokens) : "e.g. 16384"
                      }
                      onChange={(e) =>
                        updateMetadata(prefixedId, (cur) => ({
                          ...cur,
                          max_output_tokens: parseIntOpt(e.target.value),
                        }))
                      }
                    />
                  </div>
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Tool Calling Support</label>
                    <select
                      disabled={!owner}
                      className={SELECT_CLASS}
                      value={
                        meta.capabilities?.tool_calling === undefined
                          ? ""
                          : meta.capabilities.tool_calling
                            ? "true"
                            : "false"
                      }
                      onChange={(e) => {
                        const val = e.target.value;
                        updateMetadata(prefixedId, (cur) => {
                          const caps: ModelCapabilities = { ...(cur.capabilities ?? {}) };
                          if (val === "") delete caps.tool_calling;
                          else caps.tool_calling = val === "true";
                          return { ...cur, capabilities: caps };
                        });
                      }}
                    >
                      <option value="">Inherit / Auto</option>
                      <option value="true">Supported</option>
                      <option value="false">Unsupported</option>
                    </select>
                  </div>
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Reasoning Control</label>
                    <select
                      disabled={!owner}
                      className={SELECT_CLASS}
                      value={control}
                      onChange={(e) => setReasoningControl(e.target.value)}
                    >
                      <option value="">Inherit / Auto</option>
                      <option value="effort">effort</option>
                      <option value="toggle">toggle</option>
                      <option value="token_budget">token_budget</option>
                      <option value="fixed">fixed</option>
                    </select>
                  </div>
                </div>

                {control === "effort" && (
                  <div className="grid gap-3 md:grid-cols-3 items-end rounded-xl border border-border/70 bg-muted/20 p-3">
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>Supported Efforts (comma-separated)</label>
                      <input
                        className={INPUT_CLASS}
                        value={(rc?.supported_efforts ?? []).join(", ")}
                        placeholder="minimal, low, medium, high"
                        onChange={(e) => {
                          const raw = e.target.value
                            .split(",")
                            .map((s) => s.trim())
                            .filter(Boolean);
                          const unique = Array.from(new Set(raw));
                          updateMetadata(prefixedId, (cur) => {
                            const prev = cur.capabilities?.reasoning;
                            const nextDefault =
                              prev?.default_effort &&
                              (unique.length === 0 || unique.includes(prev.default_effort))
                                ? prev.default_effort
                                : undefined;
                            return {
                              ...cur,
                              capabilities: {
                                ...(cur.capabilities ?? {}),
                                reasoning: {
                                  supported: true,
                                  control: "effort",
                                  ...(unique.length > 0 ? { supported_efforts: unique } : {}),
                                  ...(nextDefault ? { default_effort: nextDefault } : {}),
                                  ...(prev?.mandatory ? { mandatory: true } : {}),
                                },
                              },
                            };
                          });
                        }}
                      />
                    </div>
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>Default Effort (optional)</label>
                      <input
                        className={INPUT_CLASS}
                        value={rc?.default_effort ?? ""}
                        placeholder={
                          rc?.supported_efforts?.length
                            ? `One of: ${rc.supported_efforts.join(", ")}`
                            : "e.g. medium"
                        }
                        onChange={(e) => {
                          const candidate = e.target.value.trim();
                          updateMetadata(prefixedId, (cur) => {
                            const prev = cur.capabilities?.reasoning;
                            const efforts = prev?.supported_efforts;
                            const validDefault =
                              candidate && (!efforts?.length || efforts.includes(candidate))
                                ? candidate
                                : undefined;
                            return {
                              ...cur,
                              capabilities: {
                                ...(cur.capabilities ?? {}),
                                reasoning: {
                                  supported: true,
                                  control: "effort",
                                  ...(efforts?.length ? { supported_efforts: efforts } : {}),
                                  ...(validDefault ? { default_effort: validDefault } : {}),
                                  ...(prev?.mandatory ? { mandatory: true } : {}),
                                },
                              },
                            };
                          });
                        }}
                      />
                    </div>
                    <div className="flex items-center pb-1">
                      <Switch
                        size="sm"
                        label="Mandatory reasoning"
                        checked={Boolean(rc?.mandatory)}
                        onChange={(checked) =>
                          updateMetadata(prefixedId, (cur) => ({
                            ...cur,
                            capabilities: {
                              ...(cur.capabilities ?? {}),
                              reasoning: {
                                supported: true,
                                control: "effort",
                                ...(cur.capabilities?.reasoning?.supported_efforts?.length
                                  ? { supported_efforts: cur.capabilities.reasoning.supported_efforts }
                                  : {}),
                                ...(cur.capabilities?.reasoning?.default_effort
                                  ? { default_effort: cur.capabilities.reasoning.default_effort }
                                  : {}),
                                ...(checked ? { mandatory: true } : {}),
                              },
                            },
                          }))
                        }
                      />
                    </div>
                  </div>
                )}

                {/* Request behavior overrides */}
                <div className="grid gap-3 border-t border-border/70 pt-3 md:grid-cols-3 items-end">
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Request Output Limit</label>
                    <input
                      type="number"
                      min={1}
                      className={INPUT_CLASS}
                      value={beh.output_limit ?? ""}
                      placeholder="Request / provider default"
                      onChange={(e) =>
                        updateBehavior(prefixedId, (cur) => ({
                          ...cur,
                          output_limit: parseIntOpt(e.target.value),
                        }))
                      }
                    />
                  </div>
                  <div className="space-y-1">
                    <label className={LABEL_CLASS}>Chat Token Parameter</label>
                    <select
                      className={SELECT_CLASS}
                      value={beh.output_token_field ?? ""}
                      onChange={(e) =>
                        updateBehavior(prefixedId, (cur) => ({
                          ...cur,
                          output_token_field: e.target.value as "" | "max_tokens",
                        }))
                      }
                    >
                      <option value="">Standard (max_completion_tokens)</option>
                      <option value="max_tokens">Legacy (max_tokens)</option>
                    </select>
                  </div>
                  <div className="flex items-center pb-1.5">
                    <Checkbox
                      size="sm"
                      label="Allow missing finish reason"
                      checked={Boolean(beh.allow_missing_finish_reason)}
                      onChange={(checked) =>
                        updateBehavior(prefixedId, (cur) => ({
                          ...cur,
                          allow_missing_finish_reason: checked,
                        }))
                      }
                    />
                  </div>
                </div>

                {/* Sampling overrides */}
                <details className="rounded-xl border border-border/70 bg-muted/15 p-3">
                  <summary className="cursor-pointer text-xs font-medium text-muted-foreground">
                    Sampling overrides
                    {cleanSampling(beh.sampling) ? " (active)" : ""}
                  </summary>
                  <div className="mt-3 space-y-3">
                    <div className="flex flex-wrap gap-2">
                      <GlassButton
                        type="button"
                        size="sm"
                        onClick={() =>
                          updateBehavior(prefixedId, (cur) => ({
                            ...cur,
                            sampling: {
                              temperature: 0,
                              top_p: 1,
                              top_k: 0,
                              min_p: 0,
                              repetition_penalty: 1,
                              presence_penalty: 0,
                              frequency_penalty: 0,
                            },
                          }))
                        }
                      >
                        Greedy / penalties off
                      </GlassButton>
                      <GlassButton
                        type="button"
                        size="sm"
                        className="text-muted-foreground"
                        onClick={() =>
                          updateBehavior(prefixedId, (cur) => ({
                            ...cur,
                            sampling: undefined,
                          }))
                        }
                      >
                        Clear sampling overrides
                      </GlassButton>
                    </div>
                    <div className="grid gap-3 md:grid-cols-4">
                      {SAMPLING_FIELDS.map((field) => (
                        <div key={field.key} className="space-y-1">
                          <label className="block font-mono text-xs font-medium text-foreground">
                            {field.key}
                          </label>
                          <input
                            type="number"
                            min={field.min}
                            max={field.max}
                            step={field.step}
                            className={INPUT_CLASS}
                            placeholder="Default"
                            value={beh.sampling?.[field.key] ?? ""}
                            onChange={(e) => {
                              const num = parseFloatOpt(e.target.value);
                              updateBehavior(prefixedId, (cur) => ({
                                ...cur,
                                sampling: {
                                  ...(cur.sampling ?? {}),
                                  [field.key]: num,
                                },
                              }));
                            }}
                          />
                          <p className="text-[11px] text-muted-foreground">{field.hint}</p>
                        </div>
                      ))}
                    </div>
                  </div>
                </details>
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}
