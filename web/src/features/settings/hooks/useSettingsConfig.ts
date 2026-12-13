import { useCallback, useEffect, useRef, useState } from "react";
import { QAPIError, type QClient } from "@/client/api";
import type {
  ConfigView,
  DecisionModelInfo,
  HealthStatus,
  ModelInfo,
  UsageSummary,
} from "@/client/types";
import { toast } from "@/components/liquid-glass/glass-toast";
import { createAutoSaver, type AutoSaveState } from "@/features/settings/autosave";
import { getIncompleteConfigReason } from "@/features/settings/settingsHelpers";

export function useSettingsConfig(client: QClient) {
  const [health, setHealth] = useState<HealthStatus | null>(null);
  const [cfg, setCfg] = useState<ConfigView | null>(null);
  const [rawJson, setRawJson] = useState("");
  const [rawJsonDirty, setRawJsonDirty] = useState(false);
  const [models, setModels] = useState<ModelInfo[]>([]);
  const [decisionModels, setDecisionModels] = useState<DecisionModelInfo[]>([]);
  const [statusMsg, setStatusMsg] = useState("");
  const [saveState, setSaveState] = useState<AutoSaveState>("idle");
  const [restartFields, setRestartFields] = useState<string[]>([]);
  const [usage, setUsage] = useState<UsageSummary | null>(null);
  const [usageLoading, setUsageLoading] = useState(true);
  const [usageError, setUsageError] = useState("");

  const usageRequestRef = useRef(0);
  const autoSaverRef = useRef<ReturnType<typeof createAutoSaver<ConfigView>> | null>(null);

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

  const reloadAll = useCallback(async () => {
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
      setRawJsonDirty(false);
      setModels(m.models);
      setDecisionModels(dm.models);
      setSaveState("idle");
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Failed to load settings");
    }
  }, [client, refreshUsage]);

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
        const msg = err instanceof QAPIError ? `${err.code}: ${err.message}` : "Auto-save failed";
        setStatusMsg(msg);
        toast.error(msg);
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
    let cancelled = false;

    void Promise.all([
      client.health(),
      client.getConfig(),
      client.listModels(),
      client.listDecisionModels(),
    ])
      .then(([h, c, m, dm]) => {
        if (cancelled) return;
        setHealth(h);
        setCfg(c);
        setRawJson(JSON.stringify(c, null, 2));
        setRawJsonDirty(false);
        setModels(m.models);
        setDecisionModels(dm.models);
        setSaveState("idle");
      })
      .catch((err) => {
        if (cancelled) return;
        setStatusMsg(err instanceof Error ? err.message : "Failed to load settings");
      });

    void client
      .getGlobalUsage()
      .then((summary) => {
        if (cancelled) return;
        setUsage(summary);
        setUsageError("");
        setUsageLoading(false);
      })
      .catch((err) => {
        if (cancelled) return;
        setUsageError(err instanceof Error ? err.message : "Failed to load usage");
        setUsageLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [client]);

  const updateCfg = useCallback((next: ConfigView) => {
    setCfg(next);
    setRawJson(JSON.stringify(next, null, 2));
    setRawJsonDirty(false);
    const incomplete = getIncompleteConfigReason(next);
    if (incomplete) {
      autoSaverRef.current?.cancel();
      setSaveState("pending");
      setStatusMsg(incomplete);
      return;
    }
    setStatusMsg("");
    autoSaverRef.current?.schedule(next);
  }, []);

  const setRawJsonDraft = useCallback((next: string) => {
    setRawJson(next);
    setRawJsonDirty(true);
  }, []);

  const handleSaveStructured = useCallback(async () => {
    if (!cfg || !autoSaverRef.current) return;
    const incomplete = getIncompleteConfigReason(cfg);
    if (incomplete) {
      autoSaverRef.current.cancel();
      setSaveState("pending");
      setStatusMsg(incomplete);
      return;
    }
    await autoSaverRef.current.flush(cfg);
  }, [cfg]);

  const handleSaveRawJson = useCallback(async () => {
    setStatusMsg("");
    try {
      const parsed = JSON.parse(rawJson) as ConfigView;
      const res = await client.putConfig(parsed);
      setRestartFields(res.restart_required_fields);
      setStatusMsg("Raw JSON configuration saved.");
      toast.success("Raw JSON configuration saved.");
      await reloadAll();
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Invalid JSON";
      setSaveState("error");
      setStatusMsg(msg);
      toast.error(msg);
      throw err;
    }
  }, [client, rawJson, reloadAll]);

  const handleRefreshModels = useCallback(async () => {
    setStatusMsg("");
    try {
      if (cfg && !getIncompleteConfigReason(cfg) && (saveState === "pending" || saveState === "error")) {
        await autoSaverRef.current?.flush(cfg);
      }
      const res = await client.refreshModels();
      const msg = `Refreshed ${res.count} models.`;
      setStatusMsg(msg);
      toast.success(msg);
      await refreshRuntimeState();
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Refresh failed";
      setStatusMsg(msg);
      toast.error(msg);
    }
  }, [cfg, client, refreshRuntimeState, saveState]);

  const handleReindex = useCallback(async () => {
    setStatusMsg("");
    try {
      const res = await client.reindexStorage();
      const msg = `Reindex started (job ${res.job_id.slice(0, 8)}).`;
      setStatusMsg(msg);
      toast.success(msg);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Reindex failed";
      setStatusMsg(msg);
      toast.error(msg);
    }
  }, [client]);

  return {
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
  };
}
