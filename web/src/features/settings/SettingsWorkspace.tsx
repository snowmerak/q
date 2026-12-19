import { Database, RefreshCw, Save } from "lucide-react";
import type { QClient } from "@/client/api";
import { GlassButton, GlassTabs, type GlassTabOption } from "@/components/liquid-glass";
import type { SettingsTab } from "@/lib/route";
import { cn } from "@/lib/utils";
import { AsrTab } from "./components/AsrTab";
import { EmbeddingsTab } from "./components/EmbeddingsTab";
import { ModelBehaviorTab } from "./components/ModelBehaviorTab";
import { ModelsAndRolesTab } from "./components/ModelsAndRolesTab";
import { ProvidersTab } from "./components/ProvidersTab";
import { RawJsonTab } from "./components/RawJsonTab";
import {
  PILL_MUTED_CLASS,
  PILL_OUTLINE_CLASS,
  SECTION_CARD_CLASS,
} from "./components/settingsStyles";
import { StorageAndServerTab } from "./components/StorageAndServerTab";
import { ToolsAndMcpTab } from "./components/ToolsAndMcpTab";
import { UsageTab } from "./components/UsageTab";
import { useSettingsConfig } from "./hooks/useSettingsConfig";
import { getIncompleteConfigReason } from "./settingsHelpers";

export function SettingsWorkspace({
  client,
  routeTab = "providers",
  onSelectTab,
}: {
  client: QClient;
  routeTab?: SettingsTab;
  onSelectTab?: (tab: SettingsTab) => void;
}) {
  const {
    health,
    cfg,
    rawJson,
    rawJsonDirty,
    models,
    decisionModels,
    statusMsg,
    saveState,
    restartFields,
    usage,
    usageLoading,
    usageError,
    updateCfg,
    setRawJsonDraft,
    handleSaveStructured,
    handleSaveRawJson,
    handleRefreshModels,
    handleReindex,
    refreshUsage,
  } = useSettingsConfig(client);

  const incompleteReason = cfg ? getIncompleteConfigReason(cfg) : null;

  const tabOptions: readonly GlassTabOption<SettingsTab>[] = cfg
    ? [
        { value: "models", label: `Models & Roles (${models.length})` },
        { value: "behavior", label: "Model Behavior" },
        { value: "providers", label: `Providers (${cfg.llm.providers.length})` },
        { value: "embeddings", label: `Embeddings ${cfg.embeddings.enabled ? "(On)" : "(Off)"}` },
        { value: "asr", label: `Voice & ASR ${cfg.asr?.enabled ? "(On)" : "(Off)"}` },
        { value: "tools", label: "Tools & MCP" },
        { value: "storage", label: "Storage & Server" },
        { value: "usage", label: "Usage" },
        { value: "raw", label: "Raw config.json" },
      ]
    : [];

  return (
    <div className="flex-1 overflow-y-auto p-6">
      <div className="mx-auto max-w-5xl space-y-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-xl font-semibold tracking-tight text-foreground">
              Settings &amp; Configuration
            </h1>
            <p className="text-sm text-muted-foreground">
              Structured changes auto-save &amp; hot-reload automatically. Manage providers, models, embeddings, Decisions, tools/MCP, and storage.
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {saveState === "saving" && <span className={PILL_MUTED_CLASS}>Saving…</span>}
            {saveState === "pending" && !statusMsg && (
              <span className={PILL_OUTLINE_CLASS}>Pending auto-save…</span>
            )}
            {saveState === "saved" && !statusMsg && (
              <span className={PILL_OUTLINE_CLASS}>All changes saved</span>
            )}
            {statusMsg && (
              <span
                className={cn(
                  saveState === "error"
                    ? "inline-flex items-center rounded-full border border-destructive/40 bg-destructive/15 px-2.5 py-0.5 text-[11px] font-medium text-destructive"
                    : PILL_OUTLINE_CLASS,
                )}
              >
                {statusMsg}
              </span>
            )}
            {cfg && ((saveState === "pending" && !incompleteReason) || saveState === "error") && (
              <GlassButton
                type="button"
                size="sm"
                icon={<Save aria-hidden="true" />}
                iconPosition="start"
                onClick={() => void handleSaveStructured()}
              >
                {saveState === "error" ? "Retry Save" : "Save Now"}
              </GlassButton>
            )}
          </div>
        </div>

        {restartFields.length > 0 && (
          <div className="rounded-xl border border-amber-500/40 bg-amber-500/10 px-4 py-2.5 text-xs text-foreground">
            Restart required for changed fields: <code>{restartFields.join(", ")}</code>
          </div>
        )}

        {/* Health & Maintenance */}
        <section className={SECTION_CARD_CLASS}>
          <div className="flex flex-wrap items-center justify-between gap-4">
            <div>
              <h2 className="text-base font-semibold text-foreground">System &amp; Storage Status</h2>
              <p className="mt-0.5 text-xs text-muted-foreground">
                {health?.reason || "All configured core services and storage backends"}
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <GlassButton
                type="button"
                size="sm"
                icon={<RefreshCw aria-hidden="true" />}
                iconPosition="start"
                onClick={() => void handleRefreshModels()}
              >
                Refresh Models
              </GlassButton>
              <GlassButton
                type="button"
                size="sm"
                icon={<Database aria-hidden="true" />}
                iconPosition="start"
                onClick={() => void handleReindex()}
              >
                Reindex Search
              </GlassButton>
            </div>
          </div>

          <div className="flex flex-wrap gap-2">
            <span
              className={cn(
                "inline-flex items-center rounded-full px-2.5 py-0.5 text-[11px] font-medium",
                health?.status === "ready"
                  ? "border border-emerald-500/35 bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
                  : health?.status === "degraded"
                    ? "border border-destructive/40 bg-destructive/15 text-destructive"
                    : PILL_OUTLINE_CLASS,
              )}
            >
              Overall: {health?.status ?? "unknown"}
            </span>
            <span className={PILL_MUTED_CLASS}>RDB: {health?.rdb ?? "—"}</span>
            <span className={PILL_MUTED_CLASS}>Search: {health?.search ?? "—"}</span>
            <span className={PILL_MUTED_CLASS}>Blob: {health?.blob ?? "—"}</span>
          </div>
        </section>

        {cfg && (
          <div className="space-y-5">
            <div className="overflow-x-auto overflow-y-hidden py-1">
              <GlassTabs<SettingsTab>
                aria-label="Settings sections"
                size="sm"
                value={routeTab}
                onValueChange={(next) => onSelectTab?.(next)}
                options={tabOptions}
              />
            </div>

            {routeTab === "models" && (
              <ModelsAndRolesTab
                cfg={cfg}
                models={models}
                decisionModels={decisionModels}
                onChange={updateCfg}
              />
            )}

            {routeTab === "behavior" && (
              <ModelBehaviorTab cfg={cfg} models={models} onChange={updateCfg} />
            )}

            {routeTab === "providers" && (
              <ProvidersTab cfg={cfg} decisionModels={decisionModels} onChange={updateCfg} />
            )}

            {routeTab === "embeddings" && (
              <EmbeddingsTab
                cfg={cfg}
                models={models}
                onChange={updateCfg}
                onReindex={handleReindex}
              />
            )}

            {routeTab === "asr" && (
              <AsrTab cfg={cfg} models={models} client={client} onChange={updateCfg} />
            )}

            {routeTab === "tools" && <ToolsAndMcpTab client={client} saved={saveState === "idle" || saveState === "saved"} cfg={cfg} onChange={updateCfg} />}

            {routeTab === "storage" && (
              <StorageAndServerTab
                cfg={cfg}
                client={client}
                health={health}
                onChange={updateCfg}
              />
            )}

            {routeTab === "usage" && (
              <UsageTab
                usage={usage}
                usageLoading={usageLoading}
                usageError={usageError}
                onRefresh={refreshUsage}
              />
            )}

            {routeTab === "raw" && (
              <RawJsonTab
                rawJson={rawJson}
                rawJsonDirty={rawJsonDirty}
                onChangeRawJson={setRawJsonDraft}
                onApplyRawJson={handleSaveRawJson}
              />
            )}
          </div>
        )}
      </div>
    </div>
  );
}
