import { useCallback, useEffect, useRef, useState } from "react";
import { Database, RefreshCw, Save } from "lucide-react";
import type { QClient } from "@/client/api";
import { QAPIError } from "@/client/api";
import type {
  ConfigView,
  DecisionModelInfo,
  HealthStatus,
  ModelInfo,
  UsageSummary,
  UsageTotals,
} from "@/client/types";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ModelSelect } from "@/components/ui/model-select";
import { ReasoningSelect, reconcileReasoningEffort } from "@/components/ui/reasoning-select";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { createAutoSaver, type AutoSaveState } from "@/features/settings/autosave";
import { ModelBehaviorSection } from "@/features/settings/ModelBehaviorSection";
import { ProvidersSection } from "@/features/settings/ProvidersSection";
import {
  EmbeddingsSection,
  StorageAndServerSection,
  ToolsAndMCPSection,
} from "@/features/settings/StorageAndToolsSection";

export function SettingsView({ client }: { client: QClient }) {
  const [health, setHealth] = useState<HealthStatus | null>(null);
  const [cfg, setCfg] = useState<ConfigView | null>(null);
  const [rawJson, setRawJson] = useState<string>("");
  const [models, setModels] = useState<ModelInfo[]>([]);
  const [decisionModels, setDecisionModels] = useState<DecisionModelInfo[]>([]);
  const [modelFilter, setModelFilter] = useState<string>("");
  const [statusMsg, setStatusMsg] = useState<string>("");
  const [saveState, setSaveState] = useState<AutoSaveState>("idle");
  const [restartFields, setRestartFields] = useState<string[]>([]);
  const [usage, setUsage] = useState<UsageSummary | null>(null);
  const [usageLoading, setUsageLoading] = useState(false);
  const [usageError, setUsageError] = useState("");
  const usageRequestRef = useRef(0);

  const refreshRuntimeState = useCallback(async () => {
    try {
      const [h, m, dm] = await Promise.all([
        client.health(),
        client.listModels(),
        client.listDecisionModels(),
      ]);
      setHealth(h);
      setModels(m.models);
      setDecisionModels(dm.models);
    } catch {
      // Runtime refresh failure must not discard local editing state.
    }
  }, [client]);

  const refreshUsage = useCallback(async () => {
    const request = ++usageRequestRef.current;
    setUsageLoading(true);
    setUsageError("");
    try {
      const summary = await client.getGlobalUsage();
      if (request === usageRequestRef.current) setUsage(summary);
    } catch (err) {
      if (request === usageRequestRef.current) {
        setUsageError(err instanceof Error ? err.message : "Failed to load usage");
      }
    } finally {
      if (request === usageRequestRef.current) setUsageLoading(false);
    }
  }, [client]);

  const loadAll = useCallback(async () => {
    void refreshUsage();
    try {
      const [h, c, m, dm] = await Promise.all([
        client.health(),
        client.getConfig(),
        client.listModels(),
        client.listDecisionModels(),
      ]);
      setHealth(h);
      setCfg(c);
      setRawJson(JSON.stringify(c, null, 2));
      setModels(m.models);
      setDecisionModels(dm.models);
      setSaveState("idle");
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Failed to load settings");
    }
  }, [client, refreshUsage]);

  const autoSaverRef = useRef<ReturnType<typeof createAutoSaver<ConfigView>> | null>(null);

  useEffect(() => {
    const saver = createAutoSaver({
      delayMs: 500,
      save: (nextCfg: ConfigView) => client.putConfig(nextCfg),
      onStateChange: (nextState) => {
        setSaveState(nextState);
        if (nextState === "saving") {
          setStatusMsg("");
        }
      },
      onSuccess: (res) => {
        setRestartFields(res.restart_required_fields);
        setStatusMsg("Auto-saved & applied.");
        void refreshRuntimeState();
      },
      onError: (err) => {
        setStatusMsg(err instanceof QAPIError ? `${err.code}: ${err.message}` : "Auto-save failed");
      },
    });
    autoSaverRef.current = saver;
    return () => {
      saver.dispose();
      if (autoSaverRef.current === saver) {
        autoSaverRef.current = null;
      }
    };
  }, [client, refreshRuntimeState]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const updateCfg = (next: ConfigView) => {
    setCfg(next);
    setRawJson(JSON.stringify(next, null, 2));
    autoSaverRef.current?.schedule(next);
  };

  const handleSaveStructured = async () => {
    if (!cfg || !autoSaverRef.current) return;
    await autoSaverRef.current.flush(cfg);
  };

  const handleSaveRawJson = async () => {
    setStatusMsg("");
    try {
      const parsed = JSON.parse(rawJson) as ConfigView;
      const res = await client.putConfig(parsed);
      setRestartFields(res.restart_required_fields);
      setStatusMsg("Raw JSON configuration saved.");
      await loadAll();
    } catch (err) {
      setSaveState("error");
      setStatusMsg(err instanceof Error ? err.message : "Invalid JSON");
    }
  };

  const handleRefreshModels = async () => {
    setStatusMsg("");
    try {
      if (cfg && (saveState === "pending" || saveState === "error")) {
        await autoSaverRef.current?.flush(cfg);
      }
      const res = await client.refreshModels();
      setStatusMsg(`Refreshed ${res.count} models.`);
      await refreshRuntimeState();
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Refresh failed");
    }
  };

  const handleReindex = async () => {
    setStatusMsg("");
    try {
      const res = await client.reindexStorage();
      setStatusMsg(`Reindex started (job ${res.job_id.slice(0, 8)}).`);
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Reindex failed");
    }
  };

  const llmModelOptions = models.map((m) => ({
    id: m.id,
    label: m.context_length ? `${m.id} · ctx ${m.context_length}` : m.id,
  }));

  const decisionOptions = [
    ...decisionModels.map((dm) => ({
      id: dm.id,
      label: `${dm.id} (${dm.protocol})`,
    })),
    ...(cfg?.decisions.models ?? []).map((dm) => ({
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
    <div className="flex-1 overflow-auto p-6">
      <div className="mx-auto max-w-5xl space-y-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-xl font-semibold tracking-tight">Settings &amp; Configuration</h1>
            <p className="text-sm text-muted-foreground">
              Structured changes auto-save &amp; hot-reload automatically. Manage providers, models, embeddings, Decisions, tools/MCP, and storage.
            </p>
          </div>
          <div className="flex items-center gap-2">
            {saveState === "saving" && <Badge variant="secondary">Saving…</Badge>}
            {saveState === "pending" && <Badge variant="outline">Pending auto-save…</Badge>}
            {saveState === "saved" && !statusMsg && (
              <Badge variant="outline">All changes saved</Badge>
            )}
            {statusMsg && (
              <Badge variant={saveState === "error" ? "destructive" : "outline"}>
                {statusMsg}
              </Badge>
            )}
            {cfg && (saveState === "pending" || saveState === "error") && (
              <Button size="sm" variant="outline" onClick={() => void handleSaveStructured()}>
                <Save className="h-4 w-4" />
                {saveState === "error" ? "Retry Save" : "Save Now"}
              </Button>
            )}
          </div>
        </div>

        {restartFields.length > 0 && (
          <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-2.5 text-xs">
            Restart required for changed fields: <code>{restartFields.join(", ")}</code>
          </div>
        )}

        {/* Health & Maintenance */}
        <Card>
          <CardHeader className="flex flex-row items-center justify-between gap-4">
            <div>
              <CardTitle>System &amp; Storage Status</CardTitle>
              <CardDescription>
                {health?.reason || "All configured core services and storage backends"}
              </CardDescription>
            </div>
            <div className="flex items-center gap-2">
              <Button variant="outline" size="sm" onClick={() => void handleRefreshModels()}>
                <RefreshCw className="h-4 w-4" />
                Refresh Models
              </Button>
              <Button variant="outline" size="sm" onClick={() => void handleReindex()}>
                <Database className="h-4 w-4" />
                Reindex Search
              </Button>
            </div>
          </CardHeader>
          <CardContent className="flex flex-wrap gap-2">
            <Badge variant={health?.status === "ready" ? "default" : "destructive"}>
              Overall: {health?.status ?? "unknown"}
            </Badge>
            <Badge variant="secondary">RDB: {health?.rdb ?? "—"}</Badge>
            <Badge variant="secondary">Search: {health?.search ?? "—"}</Badge>
            <Badge variant="secondary">Blob: {health?.blob ?? "—"}</Badge>
          </CardContent>
        </Card>

        {cfg && (
          <Tabs defaultValue="roles">
            <TabsList className="flex flex-wrap h-auto">
              <TabsTrigger value="roles">Models &amp; Roles ({models.length})</TabsTrigger>
              <TabsTrigger value="behavior">Model Behavior</TabsTrigger>
              <TabsTrigger value="providers">
                Providers ({cfg.llm.providers.length})
              </TabsTrigger>
              <TabsTrigger value="embeddings">
                Embeddings {cfg.embeddings.enabled ? "(On)" : "(Off)"}
              </TabsTrigger>
              <TabsTrigger value="tools">Tools &amp; MCP</TabsTrigger>
              <TabsTrigger value="storage">Storage &amp; Server</TabsTrigger>
              <TabsTrigger value="usage">Usage</TabsTrigger>
              <TabsTrigger value="json">Raw config.json</TabsTrigger>
            </TabsList>

            <TabsContent value="roles" className="space-y-5">
              <Card>
                <CardHeader>
                  <CardTitle>Default Role Models</CardTitle>
                  <CardDescription>
                    Select default models discovered from enabled providers. Configure providers in the Providers tab first if this list is empty.
                  </CardDescription>
                </CardHeader>
                <CardContent className="space-y-4">
                  <div className="grid gap-4 md:grid-cols-2">
                    <div className="space-y-1.5">
                      <Label htmlFor="role-chat">Default Chat Model</Label>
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
                          updateCfg({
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
                      <Label htmlFor="role-chat-effort">Chat Reasoning Effort</Label>
                      <ReasoningSelect
                        id="role-chat-effort"
                        modelId={cfg.llm.roles.chat_model ?? ""}
                        models={models}
                        value={cfg.llm.roles.chat_reasoning_effort ?? ""}
                        onChange={(effort) =>
                          updateCfg({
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
                      <Label htmlFor="role-mem">Default Memory Model</Label>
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
                          updateCfg({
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
                      <Label htmlFor="role-mem-effort">Memory Reasoning Effort</Label>
                      <ReasoningSelect
                        id="role-mem-effort"
                        modelId={cfg.llm.roles.memory_model || cfg.llm.roles.chat_model || ""}
                        models={models}
                        value={cfg.llm.roles.memory_reasoning_effort ?? ""}
                        emptyLabel="Same as Chat / Provider default"
                        onChange={(effort) =>
                          updateCfg({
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
                      <Label htmlFor="role-recall">Recall Planner Model</Label>
                      <ModelSelect
                        id="role-recall"
                        value={cfg.llm.roles.recall_planner_model ?? ""}
                        options={llmModelOptions}
                        emptyLabel="— Same as Memory Model —"
                        onChange={(v) =>
                          updateCfg({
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
                      <Label htmlFor="decisions-default-model">Decisions Default Model</Label>
                      <ModelSelect
                        id="decisions-default-model"
                        value={cfg.decisions.default_model_id ?? ""}
                        options={decisionOptions}
                        emptyLabel="— No Decisions default —"
                        customPlaceholder="decisions-model-id"
                        onChange={(v) =>
                          updateCfg({
                            ...cfg,
                            decisions: { ...cfg.decisions, default_model_id: v || undefined },
                          })
                        }
                      />
                    </div>
                  </div>

                  <div className="grid gap-4 md:grid-cols-2 pt-2 border-t border-border">
                    <div className="space-y-1.5">
                      <Label htmlFor="llm-refresh-interval">Model Cache Refresh Interval</Label>
                      <Input
                        id="llm-refresh-interval"
                        value={cfg.llm.model_cache_refresh_interval ?? ""}
                        onChange={(e) =>
                          updateCfg({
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
                      <Label htmlFor="llm-refresh-timeout">Model Cache Refresh Timeout</Label>
                      <Input
                        id="llm-refresh-timeout"
                        value={cfg.llm.model_cache_refresh_timeout ?? ""}
                        onChange={(e) =>
                          updateCfg({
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
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="flex flex-row items-center justify-between gap-4">
                  <div>
                    <CardTitle>Discovered Models ({filteredModels.length})</CardTitle>
                    <CardDescription>
                      Live model capabilities cached from <code>pkg/llm/gateway</code>.
                    </CardDescription>
                  </div>
                  <Input
                    className="w-60"
                    placeholder="Filter models…"
                    value={modelFilter}
                    onChange={(e) => setModelFilter(e.target.value)}
                  />
                </CardHeader>
                <CardContent>
                  <div className="max-h-72 overflow-auto rounded-md border border-border divide-y divide-border text-xs">
                    {filteredModels.length === 0 ? (
                      <div className="p-4 text-muted-foreground">
                        {models.length === 0
                          ? "No enabled LLM providers or models discovered yet. Add providers in the Providers tab and save."
                          : "No models match your filter."}
                      </div>
                    ) : (
                      filteredModels.map((m) => (
                        <div key={m.id} className="flex items-center justify-between px-3 py-2">
                          <span className="font-mono">{m.id}</span>
                          <div className="flex items-center gap-2 text-muted-foreground">
                            {m.context_length ? <span>ctx {m.context_length}</span> : null}
                            {m.capabilities?.tool_calling && (
                              <Badge variant="outline">tools</Badge>
                            )}
                            {m.capabilities?.acp && (
                              <Badge variant="secondary">
                                {m.capabilities.acp.available_modes?.length
                                  ? `ACP (modes: ${m.capabilities.acp.available_modes.join(", ")})`
                                  : "ACP"}
                              </Badge>
                            )}
                            {m.capabilities?.reasoning?.supported && (
                              <Badge variant="outline">
                                {m.capabilities.reasoning.supported_efforts?.length
                                  ? `reasoning: ${m.capabilities.reasoning.supported_efforts.join("/")}`
                                  : `reasoning: ${m.capabilities.reasoning.control || "supported"}`}
                              </Badge>
                            )}
                          </div>
                        </div>
                      ))
                    )}
                  </div>
                </CardContent>
              </Card>

              <Card>
                <CardHeader>
                  <CardTitle>Discovered Decisions Models ({decisionModels.length})</CardTitle>
                  <CardDescription>
                    Automatically discovered from configured Decisions providers and filtered by each provider&apos;s <code>model_filter_regex</code>.
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  <div className="max-h-56 overflow-auto rounded-md border border-border divide-y divide-border text-xs">
                    {decisionModels.length === 0 ? (
                      <div className="p-4 text-muted-foreground">
                        No Decisions models discovered yet. Configure a Decisions provider in the Providers tab and click Save or Refresh Models.
                      </div>
                    ) : (
                      decisionModels.map((dm) => (
                        <div key={dm.id} className="flex items-center justify-between px-3 py-2">
                          <span className="font-mono">{dm.id}</span>
                          <div className="flex items-center gap-2 text-muted-foreground">
                            <Badge variant="outline">{dm.protocol}</Badge>
                            <span>{dm.model}</span>
                          </div>
                        </div>
                      ))
                    )}
                  </div>
                </CardContent>
              </Card>
            </TabsContent>

            <TabsContent value="behavior">
              <ModelBehaviorSection cfg={cfg} models={models} onChange={updateCfg} />
            </TabsContent>

            <TabsContent value="providers">
              <ProvidersSection
                cfg={cfg}
                decisionModels={decisionModels}
                onChange={updateCfg}
              />
            </TabsContent>

            <TabsContent value="embeddings">
              <EmbeddingsSection
                cfg={cfg}
                models={models}
                onChange={updateCfg}
                onReindex={() => void handleReindex()}
              />
            </TabsContent>

            <TabsContent value="tools">
              <ToolsAndMCPSection cfg={cfg} onChange={updateCfg} />
            </TabsContent>

            <TabsContent value="storage">
              <StorageAndServerSection
                cfg={cfg}
                client={client}
                health={health}
                onChange={updateCfg}
              />
            </TabsContent>

            <TabsContent value="usage" className="space-y-4" aria-busy={usageLoading}>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-lg font-semibold">Token Usage</h2>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={usageLoading}
                  onClick={() => void refreshUsage()}
                >
                  <RefreshCw className={usageLoading ? "h-4 w-4 animate-spin" : "h-4 w-4"} />
                  Refresh Usage
                </Button>
              </div>
              {usageError && (
                <p role="alert" className="text-sm text-destructive">{usageError}</p>
              )}
              {usageLoading && !usage && (
                <p role="status" className="text-sm text-muted-foreground">Loading usage…</p>
              )}
              {usage && <UsageReport usage={usage} />}
            </TabsContent>

            <TabsContent value="json">
              <Card>
                <CardHeader>
                  <CardTitle>Raw config.json Editor</CardTitle>
                  <CardDescription>
                    Inspect or edit the full JSON document directly. Secret values remain in environment variables (<code>*_env</code>).
                  </CardDescription>
                </CardHeader>
                <CardContent className="space-y-3">
                  <Textarea
                    className="min-h-[420px] font-mono text-xs"
                    value={rawJson}
                    onChange={(e) => setRawJson(e.target.value)}
                  />
                  <div className="flex justify-end">
                    <Button onClick={() => void handleSaveRawJson()}>
                      <Save className="h-4 w-4" />
                      Apply Raw JSON
                    </Button>
                  </div>
                </CardContent>
              </Card>
            </TabsContent>
          </Tabs>
        )}
      </div>
    </div>
  );
}

function UsageReport({ usage }: { usage: UsageSummary }) {
  const totals = usage.totals;
  if (totals.calls === 0) {
    return <p className="text-sm text-muted-foreground">No token usage recorded yet.</p>;
  }

  const kpis = [
    { label: "Total Tokens", value: totals.total_tokens },
    { label: "Prompt Tokens", value: totals.prompt_tokens },
    { label: "Completion Tokens", value: totals.completion_tokens },
    {
      label: "Cached Tokens",
      value: totals.cached_tokens,
      detail:
        totals.prompt_tokens > 0
          ? `${((totals.cached_tokens / totals.prompt_tokens) * 100).toFixed(1)}% cache hit rate`
          : undefined,
    },
    { label: "Total Calls", value: totals.calls },
  ];
  if (totals.cache_write_tokens > 0) {
    kpis.push({ label: "Cache Write Tokens", value: totals.cache_write_tokens });
  }

  return (
    <>
      <dl className="grid grid-cols-2 gap-3 md:grid-cols-3">
        {kpis.map(({ label, value, detail }) => (
          <Card key={label} className="space-y-1 p-3">
            <dt className="text-sm text-muted-foreground">{label}</dt>
            <dd className="text-xl font-semibold tabular-nums">{value.toLocaleString()}</dd>
            {detail && <dd className="text-xs text-muted-foreground">{detail}</dd>}
          </Card>
        ))}
      </dl>
      <UsageBreakdownTable
        heading="By Category"
        groupLabel="Category"
        rows={usage.by_category.map((row) => ({ key: row.category, label: row.category, totals: row }))}
      />
      <UsageBreakdownTable
        heading="By Model"
        groupLabel="Model"
        rows={usage.by_model.map((row) => ({ key: row.model, label: row.model, totals: row }))}
      />
      <UsageBreakdownTable
        heading="By Room"
        groupLabel="Room"
        rows={(usage.by_room ?? []).map((row) => ({
          key: row.room_id,
          label: row.room_title || row.room_id || "(Global)",
          totals: row,
        }))}
      />
    </>
  );
}

function UsageBreakdownTable({
  heading,
  groupLabel,
  rows,
}: {
  heading: string;
  groupLabel: string;
  rows: { key: string; label: string; totals: UsageTotals }[];
}) {
  const columns = [
    { label: "Calls", field: "calls" },
    { label: "Prompt", field: "prompt_tokens" },
    { label: "Completion", field: "completion_tokens" },
    { label: "Cached", field: "cached_tokens" },
    { label: "Total", field: "total_tokens" },
  ] as const;

  return (
    <Card>
      <CardHeader>
        <CardTitle>{heading}</CardTitle>
      </CardHeader>
      <CardContent>
        {rows.length === 0 ? (
          <p className="text-sm text-muted-foreground">No usage recorded.</p>
        ) : (
          <div className="overflow-x-auto">
            <table aria-label={heading} className="w-full text-sm">
              <thead className="border-b border-border text-muted-foreground">
                <tr>
                  <th scope="col" className="py-2 pr-3 text-left font-medium">
                    {groupLabel}
                  </th>
                  {columns.map(({ label, field }) => (
                    <th key={field} scope="col" className="py-2 pl-3 text-right font-medium">
                      {label}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {rows.map(({ key, label, totals }) => (
                  <tr key={key}>
                    <th scope="row" className="min-w-32 break-words py-2 pr-3 text-left font-medium">
                      {label}
                    </th>
                    {columns.map(({ field }) => (
                      <td key={field} className="py-2 pl-3 text-right tabular-nums">
                        {totals[field].toLocaleString()}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CardContent>
    </Card>
  );
}
