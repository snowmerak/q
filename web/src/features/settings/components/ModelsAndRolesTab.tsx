import { ModelGroups } from "./ModelGroups";
import { useState } from "react";
import { Search } from "lucide-react";
import type { ConfigView, DecisionModelInfo, ModelInfo } from "@/client/types";
import { ModelSelect } from "@/components/app/ModelSelect";
import { ReasoningSelect } from "@/components/app/ReasoningSelect";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import { reconcileReasoningEffort } from "@/lib/reasoning";
import {
  INPUT_CLASS,
  LABEL_CLASS,
  PILL_MUTED_CLASS,
  PILL_OUTLINE_CLASS,
  SECTION_CARD_CLASS,
} from "./settingsStyles";

export function ModelsAndRolesTab({
  cfg,
  models,
  decisionModels,
  onChange,
}: {
  cfg: ConfigView;
  models: ModelInfo[];
  decisionModels: DecisionModelInfo[];
  onChange: (next: ConfigView) => void;
}) {
  const [modelFilter, setModelFilter] = useState("");

  const llmModelOptions = models.filter(m => !m.id.startsWith("group:")).map((m) => ({
    id: m.id,
    label: m.context_length ? `${m.id} · ctx ${m.context_length}` : m.id,
  }));

  for (const name of Object.keys(cfg.llm.model_groups ?? {})) {
    llmModelOptions.push({ id: "group:" + name, label: "group:" + name });
  }

  const decisionOptions = [
    ...decisionModels.map((dm) => ({
      id: dm.id,
      label: `${dm.id} (${dm.protocol})`,
    })),
    ...(cfg.decisions.models ?? []).map((dm) => ({
      id: dm.id,
      label: dm.label ? `${dm.id} — ${dm.label}` : dm.id,
    })),
  ];

  const filteredModels = models.filter((m) =>
    modelFilter.trim() === ""
      ? true
      : m.id.toLowerCase().includes(modelFilter.trim().toLowerCase()),
  );

  return (
    <div className="space-y-5">
      <section className={SECTION_CARD_CLASS}>
        <div>
          <h2 className="text-base font-semibold text-foreground">Default Role Models</h2>
          <p className="mt-0.5 text-xs text-muted-foreground">
            Select default models discovered from enabled providers. Configure providers in the Providers tab first if this list is empty.
          </p>
        </div>

        <div className="grid gap-4 md:grid-cols-2">
          <div className="space-y-1.5">
            <label htmlFor="role-chat" className={LABEL_CLASS}>
              Default Chat Model
            </label>
            <ModelSelect
              id="role-chat"
              value={cfg.llm.roles.chat_model ?? ""}
              options={llmModelOptions}
              emptyLabel="— Select chat model —"
              onChange={(v) => {
                const nextChat = v || undefined;
                const nextEffort = reconcileReasoningEffort(
                  v,
                  cfg.llm.roles.chat_reasoning_effort ?? "",
                  models,
                );
                onChange({
                  ...cfg,
                  llm: {
                    ...cfg.llm,
                    roles: {
                      ...cfg.llm.roles,
                      chat_model: nextChat,
                      chat_reasoning_effort: nextEffort || undefined,
                    },
                  },
                });
              }}
            />
          </div>

          <div className="space-y-1.5">
            <label htmlFor="role-chat-effort" className={LABEL_CLASS}>
              Chat Reasoning Effort
            </label>
            <ReasoningSelect
              id="role-chat-effort"
              modelId={cfg.llm.roles.chat_model ?? ""}
              models={models}
              value={cfg.llm.roles.chat_reasoning_effort ?? ""}
              onChange={(effort) =>
                onChange({
                  ...cfg,
                  llm: {
                    ...cfg.llm,
                    roles: {
                      ...cfg.llm.roles,
                      chat_reasoning_effort: effort || undefined,
                    },
                  },
                })
              }
            />
          </div>

          <div className="space-y-1.5">
            <label htmlFor="role-mem" className={LABEL_CLASS}>
              Default Memory Model
            </label>
            <ModelSelect
              id="role-mem"
              value={cfg.llm.roles.memory_model ?? ""}
              options={llmModelOptions}
              emptyLabel="— Same as Chat Model —"
              onChange={(v) => {
                const nextMem = v || undefined;
                const effectiveMem = v || cfg.llm.roles.chat_model || "";
                const nextEffort = reconcileReasoningEffort(
                  effectiveMem,
                  cfg.llm.roles.memory_reasoning_effort ?? "",
                  models,
                );
                onChange({
                  ...cfg,
                  llm: {
                    ...cfg.llm,
                    roles: {
                      ...cfg.llm.roles,
                      memory_model: nextMem,
                      memory_reasoning_effort: nextEffort || undefined,
                    },
                  },
                });
              }}
            />
          </div>

          <div className="space-y-1.5">
            <label htmlFor="role-mem-effort" className={LABEL_CLASS}>
              Memory Reasoning Effort
            </label>
            <ReasoningSelect
              id="role-mem-effort"
              modelId={cfg.llm.roles.memory_model || cfg.llm.roles.chat_model || ""}
              models={models}
              value={cfg.llm.roles.memory_reasoning_effort ?? ""}
              emptyLabel="Same as Chat / Provider default"
              onChange={(effort) =>
                onChange({
                  ...cfg,
                  llm: {
                    ...cfg.llm,
                    roles: {
                      ...cfg.llm.roles,
                      memory_reasoning_effort: effort || undefined,
                    },
                  },
                })
              }
            />
          </div>

          <div className="space-y-1.5">
            <label htmlFor="role-recall" className={LABEL_CLASS}>
              Recall Planner Model
            </label>
            <ModelSelect
              id="role-recall"
              value={cfg.llm.roles.recall_planner_model ?? ""}
              options={llmModelOptions}
              emptyLabel="— Same as Memory Model —"
              onChange={(v) =>
                onChange({
                  ...cfg,
                  llm: {
                    ...cfg.llm,
                    roles: { ...cfg.llm.roles, recall_planner_model: v || undefined },
                  },
                })
              }
            />
            <p className="text-[11px] text-muted-foreground">
              Auto-pinned to minimal → low reasoning effort.
            </p>
          </div>

          <div className="space-y-1.5">
            <label htmlFor="decisions-default-model" className={LABEL_CLASS}>
              Decisions Default Model
            </label>
            <ModelSelect
              id="decisions-default-model"
              value={cfg.decisions.default_model_id ?? ""}
              options={decisionOptions}
              emptyLabel="— No Decisions default —"
              customPlaceholder="decisions-model-id"
              onChange={(v) =>
                onChange({
                  ...cfg,
                  decisions: { ...cfg.decisions, default_model_id: v || undefined },
                })
              }
            />
          </div>
        </div>

        <div className="grid gap-4 border-t border-border/70 pt-4 md:grid-cols-2">
          <div className="space-y-1.5">
            <label htmlFor="llm-refresh-interval" className={LABEL_CLASS}>
              Model Cache Refresh Interval
            </label>
            <input
              id="llm-refresh-interval"
              className={INPUT_CLASS}
              value={cfg.llm.model_cache_refresh_interval ?? ""}
              onChange={(e) =>
                onChange({
                  ...cfg,
                  llm: {
                    ...cfg.llm,
                    model_cache_refresh_interval: e.target.value || undefined,
                  },
                })
              }
              placeholder="5m"
            />
          </div>
          <div className="space-y-1.5">
            <label htmlFor="llm-refresh-timeout" className={LABEL_CLASS}>
              Model Cache Refresh Timeout
            </label>
            <input
              id="llm-refresh-timeout"
              className={INPUT_CLASS}
              value={cfg.llm.model_cache_refresh_timeout ?? ""}
              onChange={(e) =>
                onChange({
                  ...cfg,
                  llm: {
                    ...cfg.llm,
                    model_cache_refresh_timeout: e.target.value || undefined,
                  },
                })
              }
              placeholder="15s"
            />
          </div>
        </div>
      </section>

      <ModelGroups cfg={cfg} models={models} onChange={onChange} />

      <section className={SECTION_CARD_CLASS}>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="text-base font-semibold text-foreground">
              Discovered Models ({filteredModels.length})
            </h2>
            <p className="mt-0.5 text-xs text-muted-foreground">
              Live model capabilities cached from <code>pkg/llm/gateway</code>.
            </p>
          </div>
          <GlassInput
            size="sm"
            start={<Search className="h-3.5 w-3.5" aria-hidden="true" />}
            value={modelFilter}
            onValueChange={setModelFilter}
            placeholder="Filter models…"
            aria-label="Filter discovered models"
            className="w-60"
          />
        </div>

        <div className="max-h-72 overflow-y-auto rounded-xl border border-border/80 bg-background/85 divide-y divide-border/70 text-xs">
          {filteredModels.length === 0 ? (
            <div className="p-4 text-muted-foreground">
              {models.length === 0
                ? "No enabled LLM providers or models discovered yet. Add providers in the Providers tab and save."
                : "No models match your filter."}
            </div>
          ) : (
            filteredModels.map((m) => (
              <div key={m.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                <span className="font-mono text-foreground">{m.id}</span>
                <div className="flex flex-wrap items-center gap-1.5 text-muted-foreground">
                  {m.context_length ? <span>ctx {m.context_length}</span> : null}
                  {m.capabilities?.tool_calling && (
                    <span className={PILL_OUTLINE_CLASS}>tools</span>
                  )}
                  {m.capabilities?.acp && (
                    <span className={PILL_MUTED_CLASS}>
                      {m.capabilities.acp.available_modes?.length
                        ? `ACP (modes: ${m.capabilities.acp.available_modes.join(", ")})`
                        : "ACP"}
                    </span>
                  )}
                  {m.capabilities?.reasoning?.supported && (
                    <span className={PILL_OUTLINE_CLASS}>
                      {m.capabilities.reasoning.supported_efforts?.length
                        ? `reasoning: ${m.capabilities.reasoning.supported_efforts.join("/")}`
                        : `reasoning: ${m.capabilities.reasoning.control || "supported"}`}
                    </span>
                  )}
                </div>
              </div>
            ))
          )}
        </div>
      </section>

      <section className={SECTION_CARD_CLASS}>
        <div>
          <h2 className="text-base font-semibold text-foreground">
            Discovered Decisions Models ({decisionModels.length})
          </h2>
          <p className="mt-0.5 text-xs text-muted-foreground">
            Automatically discovered from configured Decisions providers and filtered by each provider&apos;s{" "}
            <code>model_filter_regex</code>.
          </p>
        </div>

        <div className="max-h-56 overflow-y-auto rounded-xl border border-border/80 bg-background/85 divide-y divide-border/70 text-xs">
          {decisionModels.length === 0 ? (
            <div className="p-4 text-muted-foreground">
              No Decisions models discovered yet. Configure a Decisions provider in the Providers tab and click Save or Refresh Models.
            </div>
          ) : (
            decisionModels.map((dm) => (
              <div key={dm.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                <span className="font-mono text-foreground">{dm.id}</span>
                <div className="flex items-center gap-2 text-muted-foreground">
                  <span className={PILL_OUTLINE_CLASS}>{dm.protocol}</span>
                  <span>{dm.model}</span>
                </div>
              </div>
            ))
          )}
        </div>
      </section>
    </div>
  );
}
