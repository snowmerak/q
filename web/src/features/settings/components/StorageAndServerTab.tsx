import { useCallback, useEffect, useState } from "react";
import { Check, Copy, RefreshCw, Smartphone, Trash2 } from "lucide-react";
import type { QClient } from "@/client/api";
import type {
  ConfigView,
  HealthStatus,
  LoomGCResult,
  LoomStats,
  MobileWebConfig,
} from "@/client/types";
import { GlassButton } from "@/components/liquid-glass";
import { Switch } from "@/components/liquid-glass/controls/Switch";
import { cn } from "@/lib/utils";
import { formatBytes, parseFloatOpt, parseIntOpt } from "../settingsHelpers";
import { GatewaySettings } from "./GatewaySettings";
import { ProviderCredentialsSettings } from "./ProviderCredentialsSettings";
import {
  INPUT_CLASS,
  LABEL_CLASS,
  PILL_MUTED_CLASS,
  PILL_OUTLINE_CLASS,
  SECTION_CARD_CLASS,
  SELECT_CLASS,
  TEXTAREA_CLASS,
} from "./settingsStyles";

export function StorageAndServerTab({
  cfg,
  client,
  health,
  onChange,
}: {
  cfg: ConfigView;
  client?: QClient;
  health?: HealthStatus | null;
  onChange: (next: ConfigView) => void;
}) {
  const { server, storage } = cfg;
  const mobileWeb: MobileWebConfig = server.mobile_web ?? {
    enabled: false,
    listen_ip: "0.0.0.0",
    port: 17071,
  };
  const loomGC = storage.blob.loom_gc ?? {};
  const [loomStats, setLoomStats] = useState<LoomStats | null>(null);
  const [loomBusy, setLoomBusy] = useState(false);
  const [loomStatus, setLoomStatus] = useState("");
  const [copiedUrl, setCopiedUrl] = useState("");
  const [portDraft, setPortDraft] = useState<string | null>(null);

  const effectivePortDraft = portDraft ?? String(mobileWeb.port || 17071);

  const updateMobileWeb = (patch: Partial<MobileWebConfig>) =>
    onChange({
      ...cfg,
      server: {
        ...server,
        mobile_web: { ...mobileWeb, ...patch },
      },
    });

  const handleCopyUrl = async (url: string) => {
    try {
      await navigator.clipboard.writeText(url);
      setCopiedUrl(url);
      setTimeout(() => {
        setCopiedUrl((cur) => (cur === url ? "" : cur));
      }, 1800);
    } catch {
      // Clipboard API may be unavailable in non-secure contexts; URL remains selectable.
    }
  };

  const refreshLoomStats = useCallback(async () => {
    if (!client) return;
    try {
      const stats = await client.getLoomStats();
      setLoomStats(stats);
    } catch (err) {
      setLoomStatus(err instanceof Error ? err.message : "Failed to load Loom stats");
    }
  }, [client]);

  useEffect(() => {
    if (!client) return;
    let cancelled = false;
    void client
      .getLoomStats()
      .then((stats) => {
        if (!cancelled) setLoomStats(stats);
      })
      .catch((err) => {
        if (!cancelled) {
          setLoomStatus(err instanceof Error ? err.message : "Failed to load Loom stats");
        }
      });
    return () => {
      cancelled = true;
    };
  }, [client, storage.blob.loom_max_store_bytes]);

  const handleRunLoomGC = async (dryRun: boolean) => {
    if (!client) return;
    setLoomBusy(true);
    setLoomStatus("");
    try {
      const res: LoomGCResult = await client.runLoomGC(dryRun);
      if (dryRun) {
        setLoomStatus(
          `Preview: ${res.artifacts_removed} artifacts, ${res.blobs_removed} blobs (${formatBytes(res.bytes_reclaimed)}) would be reclaimed.`,
        );
      } else {
        setLoomStats(res.after);
        setLoomStatus(
          `Collected ${res.artifacts_removed} artifacts, ${res.blobs_removed} blobs (${formatBytes(res.bytes_reclaimed)} reclaimed).`,
        );
      }
    } catch (err) {
      setLoomStatus(err instanceof Error ? err.message : "Loom GC failed");
    } finally {
      setLoomBusy(false);
    }
  };

  const updateLoomGC = (patch: Partial<NonNullable<ConfigView["storage"]["blob"]["loom_gc"]>>) =>
    onChange({
      ...cfg,
      storage: {
        ...storage,
        blob: {
          ...storage.blob,
          loom_gc: { ...loomGC, ...patch },
        },
      },
    });

  const mwStatus = health?.mobile_web;
  const desktopStatus = health?.desktop;
  const effectiveStartAtLogin = server.start_at_login ?? mobileWeb.enabled;
  const portDraftNum = Number(effectivePortDraft.trim());
  const portInvalid =
    effectivePortDraft.trim() === "" ||
    !Number.isInteger(portDraftNum) ||
    portDraftNum < 1 ||
    portDraftNum > 65535;
  const portDirty = effectivePortDraft.trim() !== String(mobileWeb.port || 17071);

  const commitPortDraft = () => {
    if (!portInvalid && portDirty) {
      updateMobileWeb({ port: portDraftNum });
      setPortDraft(null);
    }
  };

  return (
    <div className="space-y-5">
      <GatewaySettings
        value={server.gateway}
        status={health?.gateway}
        onChange={(gateway) => onChange({ ...cfg, server: { ...server, gateway } })}
        onCopy={handleCopyUrl}
        copiedUrl={copiedUrl}
      />
      <ProviderCredentialsSettings
        value={cfg.provider_environment}
        client={client}
        onChange={(provider_environment) => onChange({ ...cfg, provider_environment })}
      />
      <section className={SECTION_CARD_CLASS}>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="space-y-1">
            <h2 className="flex items-center gap-2 text-base font-semibold text-foreground">
              <Smartphone className="h-4 w-4 text-primary" aria-hidden="true" />
              Mobile Web Server (Rooms Only)
            </h2>
            <p className="text-xs text-muted-foreground">
              Host a dedicated Rooms-only web interface inside the desktop app or CLI server. Changes apply live without restart.
            </p>
          </div>
          {mwStatus && (
            <span
              className={cn(
                "inline-flex items-center rounded-full px-2.5 py-0.5 text-[11px] font-medium",
                mwStatus.error
                  ? "bg-destructive/15 text-destructive border border-destructive/30"
                  : mwStatus.running
                    ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 border border-emerald-500/30"
                    : "border border-border/80 bg-muted/60 text-muted-foreground",
              )}
            >
              {mwStatus.error ? "Bind Error" : mwStatus.running ? "Listening" : "Stopped"}
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center justify-between gap-4 rounded-xl border border-border/70 bg-muted/20 px-4 py-3">
          <div className="space-y-0.5">
            <span className="text-sm font-medium text-foreground">Enable Mobile Web Server</span>
            <p className="text-xs text-muted-foreground">
              Serves only Rooms chat, approvals, questions, and directory picker routes. Settings &amp; character editing remain blocked.
            </p>
          </div>
          <Switch
            size="md"
            label=""
            checked={mobileWeb.enabled}
            onChange={(checked) => updateMobileWeb({ enabled: checked })}
          />
        </div>

        {(mobileWeb.enabled || mobileWeb.listen_ip === "0.0.0.0") && (
          <div className="rounded-xl border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-foreground">
            Anyone who can reach this IP and port can access Rooms, approve tool executions, and browse directories without login. Prefer <code>127.0.0.1</code>, a trusted LAN/Tailscale IP, and configure <code>tools.allowed_roots</code> under Tools &amp; MCP.
          </div>
        )}

        <div className="grid gap-4 md:grid-cols-2">
          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <label htmlFor="mw-listen-ip" className={LABEL_CLASS}>
                Listen IP
              </label>
              <div className="flex items-center gap-1">
                {(["0.0.0.0", "127.0.0.1"] as const).map((ip) => (
                  <button
                    key={ip}
                    type="button"
                    className={cn(
                      "rounded-md border px-2 py-0.5 text-[11px] font-mono transition-colors",
                      mobileWeb.listen_ip === ip
                        ? "border-primary/50 bg-primary/10 text-foreground"
                        : "border-border/80 bg-background text-muted-foreground hover:text-foreground",
                    )}
                    onClick={() => updateMobileWeb({ listen_ip: ip })}
                  >
                    {ip}
                  </button>
                ))}
              </div>
            </div>
            <input
              id="mw-listen-ip"
              className={`${INPUT_CLASS} font-mono text-xs`}
              value={mobileWeb.listen_ip}
              onChange={(e) => updateMobileWeb({ listen_ip: e.target.value })}
              placeholder="0.0.0.0"
            />
            <p className="text-[11px] text-muted-foreground">
              Use <code>0.0.0.0</code> for phone/LAN/Tailscale access, or <code>127.0.0.1</code> for local testing.
            </p>
          </div>

          <div className="space-y-1.5">
            <label htmlFor="mw-port" className={LABEL_CLASS}>
              Port
            </label>
            <div className="flex items-center gap-2">
              <input
                id="mw-port"
                type="number"
                min={1}
                max={65535}
                className={`${INPUT_CLASS} font-mono text-xs`}
                value={effectivePortDraft}
                onChange={(e) => setPortDraft(e.target.value)}
                onBlur={commitPortDraft}
                onKeyDown={(e) => {
                  if (e.key === "Enter") {
                    e.preventDefault();
                    commitPortDraft();
                  }
                }}
                placeholder="17071"
              />
              {portDirty && !portInvalid && (
                <GlassButton type="button" size="sm" onClick={commitPortDraft}>
                  Apply
                </GlassButton>
              )}
            </div>
            {portInvalid ? (
              <p className="text-[11px] text-destructive">
                Enter a valid port between 1 and 65535.
              </p>
            ) : portDirty ? (
              <p className="text-[11px] text-muted-foreground">
                Press Enter or click Apply to bind port <code>{portDraftNum}</code>.
              </p>
            ) : (
              <p className="text-[11px] text-muted-foreground">
                Default port: <code>17071</code>
              </p>
            )}
          </div>
        </div>

        {!health?.work_session && (
          <div className="flex flex-wrap items-center justify-between gap-4 rounded-xl border border-border/80 bg-background/85 px-4 py-3">
            <div className="min-w-0 flex-1 space-y-1">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-sm font-medium text-foreground">
                  Start Q Desktop at System Login
                </span>
                {desktopStatus?.managed && (
                  <span className={desktopStatus.start_at_login ? PILL_MUTED_CLASS : PILL_OUTLINE_CLASS}>
                    {desktopStatus.start_at_login ? "OS Registered" : "OS Off"}
                  </span>
                )}
              </div>
              <p className="text-xs text-muted-foreground">
                {server.start_at_login === undefined
                  ? "Automatic mode: follows Mobile Web enabled state."
                  : server.start_at_login
                    ? "Explicitly enabled: desktop shell launches minimized to the system tray on boot."
                    : "Explicitly disabled: desktop shell will not auto-start on boot."}
              </p>
              {desktopStatus?.autostart_error && (
                <p className="text-xs text-destructive">
                  Autostart registration error: {desktopStatus.autostart_error}
                </p>
              )}
            </div>
            <div className="flex shrink-0 items-center gap-2">
              {server.start_at_login !== undefined && (
                <GlassButton
                  type="button"
                  size="sm"
                  onClick={() =>
                    onChange({
                      ...cfg,
                      server: { ...server, start_at_login: undefined },
                    })
                  }
                >
                  Auto
                </GlassButton>
              )}
              <Switch
                size="md"
                label=""
                checked={effectiveStartAtLogin}
                onChange={(checked) =>
                  onChange({
                    ...cfg,
                    server: { ...server, start_at_login: checked },
                  })
                }
              />
            </div>
          </div>
        )}

        {mwStatus?.error && (
          <div className="rounded-xl border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
            Failed to bind Mobile Web listener: <code>{mwStatus.error}</code>
          </div>
        )}

        {mwStatus?.running && (mwStatus.urls?.length ?? 0) > 0 && (
          <div className="space-y-2 rounded-xl border border-border/70 bg-muted/20 p-3">
            <div className="flex items-center justify-between text-xs font-medium text-foreground">
              <span>Reachable Mobile Web URLs</span>
              {mwStatus.bound_address && (
                <span className="font-mono text-[11px] text-muted-foreground">
                  Bound: {mwStatus.bound_address}
                </span>
              )}
            </div>
            <div className="space-y-1.5">
              {mwStatus.urls?.map((url) => (
                <div
                  key={url}
                  className="flex items-center justify-between gap-2 rounded-lg border border-border/80 bg-background px-2.5 py-1.5"
                >
                  <code className="truncate font-mono text-xs select-all text-foreground">{url}</code>
                  <GlassButton
                    type="button"
                    size="sm"
                    icon={
                      copiedUrl === url ? (
                        <Check className="text-emerald-500" aria-hidden="true" />
                      ) : (
                        <Copy aria-hidden="true" />
                      )
                    }
                    iconPosition="start"
                    className="shrink-0"
                    onClick={() => void handleCopyUrl(url)}
                  >
                    {copiedUrl === url ? "Copied" : "Copy"}
                  </GlassButton>
                </div>
              ))}
            </div>
          </div>
        )}
      </section>

      <section className={SECTION_CARD_CLASS}>
        <div>
          <h2 className="text-base font-semibold text-foreground">HTTP Server</h2>
          <p className="mt-0.5 text-xs text-muted-foreground">
            Server bind address and CORS settings. Changes here usually require a restart.
          </p>
        </div>

        <div className="grid gap-4 md:grid-cols-2 items-end">
          <div className="space-y-1.5">
            <label htmlFor="srv-listen" className={LABEL_CLASS}>
              Listen Address
            </label>
            <input
              id="srv-listen"
              className={INPUT_CLASS}
              value={server.listen}
              onChange={(e) =>
                onChange({ ...cfg, server: { ...server, listen: e.target.value } })
              }
              placeholder="127.0.0.1:17070"
            />
          </div>
          <div className="pb-1">
            <Switch
              size="md"
              label="Open Browser on CLI Start"
              checked={server.open_browser}
              onChange={(checked) =>
                onChange({ ...cfg, server: { ...server, open_browser: checked } })
              }
            />
          </div>
        </div>

        <div className="space-y-1.5">
          <label htmlFor="srv-cors" className={LABEL_CLASS}>
            CORS Allowed Origins (one per line)
          </label>
          <textarea
            id="srv-cors"
            className={`${TEXTAREA_CLASS} min-h-[70px]`}
            value={(server.cors_origins ?? []).join("\n")}
            onChange={(e) => {
              const list = e.target.value
                .split("\n")
                .map((s) => s.trim())
                .filter(Boolean);
              onChange({
                ...cfg,
                server: { ...server, cors_origins: list.length > 0 ? list : undefined },
              });
            }}
            placeholder="http://localhost:5173"
          />
        </div>
      </section>

      <section className={SECTION_CARD_CLASS}>
        <div>
          <h2 className="text-base font-semibold text-foreground">Composable Storage Backends</h2>
          <p className="mt-0.5 text-xs text-muted-foreground">
            Select RDB authority, Search projection, and Blob storage drivers. Storage driver changes require restarting <code>q</code>.
          </p>
        </div>

        {/* RDB */}
        <div className="grid gap-4 md:grid-cols-2">
          <div className="space-y-1.5">
            <label htmlFor="rdb-driver" className={LABEL_CLASS}>
              RDB Driver (Authority)
            </label>
            <select
              id="rdb-driver"
              className={SELECT_CLASS}
              value={storage.rdb.driver}
              onChange={(e) =>
                onChange({
                  ...cfg,
                  storage: { ...storage, rdb: { ...storage.rdb, driver: e.target.value } },
                })
              }
            >
              <option value="sqlite">sqlite (local)</option>
              <option value="postgres">postgres</option>
              <option value="mysql">mysql</option>
            </select>
          </div>
          {storage.rdb.driver === "sqlite" ? (
            <div className="space-y-1.5">
              <label htmlFor="rdb-sqlite-path" className={LABEL_CLASS}>
                SQLite File Path
              </label>
              <input
                id="rdb-sqlite-path"
                className={INPUT_CLASS}
                value={storage.rdb.sqlite_path ?? ""}
                onChange={(e) =>
                  onChange({
                    ...cfg,
                    storage: {
                      ...storage,
                      rdb: { ...storage.rdb, sqlite_path: e.target.value || undefined },
                    },
                  })
                }
                placeholder="q.sqlite"
              />
            </div>
          ) : (
            <div className="space-y-1.5">
              <label htmlFor="rdb-dsn-env" className={LABEL_CLASS}>
                DSN Env Var
              </label>
              <input
                id="rdb-dsn-env"
                className={INPUT_CLASS}
                value={storage.rdb.dsn_env ?? ""}
                onChange={(e) =>
                  onChange({
                    ...cfg,
                    storage: {
                      ...storage,
                      rdb: { ...storage.rdb, dsn_env: e.target.value || undefined },
                    },
                  })
                }
                placeholder="Q_RDB_DSN"
              />
            </div>
          )}
        </div>

        {/* Search */}
        <div className="space-y-3 border-t border-border/70 pt-4">
          <div className="grid gap-4 md:grid-cols-2">
            <div className="space-y-1.5">
              <label htmlFor="search-driver" className={LABEL_CLASS}>
                Search Driver (Projection)
              </label>
              <select
                id="search-driver"
                className={SELECT_CLASS}
                value={storage.search.driver}
                onChange={(e) =>
                  onChange({
                    ...cfg,
                    storage: {
                      ...storage,
                      search: { ...storage.search, driver: e.target.value },
                    },
                  })
                }
              >
                <option value="bleve">bleve (embedded Bleve + HNSW)</option>
                <option value="opensearch">opensearch</option>
              </select>
            </div>
          </div>

          {storage.search.driver === "opensearch" && (
            <div className="grid gap-3 md:grid-cols-3 rounded-xl border border-border/80 bg-background/85 p-3">
              <div className="space-y-1">
                <label className={LABEL_CLASS}>Endpoint</label>
                <input
                  className={INPUT_CLASS}
                  value={storage.search.opensearch?.endpoint ?? ""}
                  onChange={(e) =>
                    onChange({
                      ...cfg,
                      storage: {
                        ...storage,
                        search: {
                          ...storage.search,
                          opensearch: {
                            ...storage.search.opensearch,
                            endpoint: e.target.value || undefined,
                          },
                        },
                      },
                    })
                  }
                  placeholder="http://127.0.0.1:9200"
                />
              </div>
              <div className="space-y-1">
                <label className={LABEL_CLASS}>Index Prefix</label>
                <input
                  className={INPUT_CLASS}
                  value={storage.search.opensearch?.index_prefix ?? ""}
                  onChange={(e) =>
                    onChange({
                      ...cfg,
                      storage: {
                        ...storage,
                        search: {
                          ...storage.search,
                          opensearch: {
                            ...storage.search.opensearch,
                            index_prefix: e.target.value || undefined,
                          },
                        },
                      },
                    })
                  }
                  placeholder="q"
                />
              </div>
              <div className="space-y-1">
                <label className={LABEL_CLASS}>Timeout (ms)</label>
                <input
                  type="number"
                  min={0}
                  className={INPUT_CLASS}
                  value={storage.search.opensearch?.timeout_ms ?? ""}
                  onChange={(e) =>
                    onChange({
                      ...cfg,
                      storage: {
                        ...storage,
                        search: {
                          ...storage.search,
                          opensearch: {
                            ...storage.search.opensearch,
                            timeout_ms: parseIntOpt(e.target.value),
                          },
                        },
                      },
                    })
                  }
                />
              </div>
              <div className="space-y-1">
                <label className={LABEL_CLASS}>Username</label>
                <input
                  className={INPUT_CLASS}
                  value={storage.search.opensearch?.username ?? ""}
                  onChange={(e) =>
                    onChange({
                      ...cfg,
                      storage: {
                        ...storage,
                        search: {
                          ...storage.search,
                          opensearch: {
                            ...storage.search.opensearch,
                            username: e.target.value || undefined,
                          },
                        },
                      },
                    })
                  }
                />
              </div>
              <div className="space-y-1">
                <label className={LABEL_CLASS}>Password Env Var</label>
                <input
                  className={INPUT_CLASS}
                  value={storage.search.opensearch?.password_env ?? ""}
                  onChange={(e) =>
                    onChange({
                      ...cfg,
                      storage: {
                        ...storage,
                        search: {
                          ...storage.search,
                          opensearch: {
                            ...storage.search.opensearch,
                            password_env: e.target.value || undefined,
                          },
                        },
                      },
                    })
                  }
                />
              </div>
              <div className="space-y-1">
                <label className={LABEL_CLASS}>Bearer Token Env Var</label>
                <input
                  className={INPUT_CLASS}
                  value={storage.search.opensearch?.bearer_token_env ?? ""}
                  onChange={(e) =>
                    onChange({
                      ...cfg,
                      storage: {
                        ...storage,
                        search: {
                          ...storage.search,
                          opensearch: {
                            ...storage.search.opensearch,
                            bearer_token_env: e.target.value || undefined,
                          },
                        },
                      },
                    })
                  }
                />
              </div>
            </div>
          )}
        </div>

        {/* Blob & Loom GC */}
        <div className="space-y-3 border-t border-border/70 pt-4">
          <div className="grid gap-3 md:grid-cols-4">
            <div className="space-y-1.5">
              <label htmlFor="blob-driver" className={LABEL_CLASS}>
                Blob Driver
              </label>
              <select
                id="blob-driver"
                className={SELECT_CLASS}
                value={storage.blob.driver}
                onChange={(e) =>
                  onChange({
                    ...cfg,
                    storage: { ...storage, blob: { ...storage.blob, driver: e.target.value } },
                  })
                }
              >
                <option value="local">local</option>
                <option value="s3">s3</option>
              </select>
            </div>
            <div className="space-y-1.5">
              <label className={LABEL_CLASS}>Max Upload Bytes</label>
              <input
                type="number"
                min={0}
                className={INPUT_CLASS}
                value={storage.blob.max_upload_bytes ?? ""}
                onChange={(e) =>
                  onChange({
                    ...cfg,
                    storage: {
                      ...storage,
                      blob: { ...storage.blob, max_upload_bytes: parseIntOpt(e.target.value) },
                    },
                  })
                }
              />
            </div>
            <div className="space-y-1.5">
              <label className={LABEL_CLASS}>Loom Max Artifact Bytes</label>
              <input
                type="number"
                min={0}
                className={INPUT_CLASS}
                value={storage.blob.loom_max_artifact_bytes ?? ""}
                onChange={(e) =>
                  onChange({
                    ...cfg,
                    storage: {
                      ...storage,
                      blob: {
                        ...storage.blob,
                        loom_max_artifact_bytes: parseIntOpt(e.target.value),
                      },
                    },
                  })
                }
              />
            </div>
            <div className="space-y-1.5">
              <label className={LABEL_CLASS}>Loom Max Store Bytes</label>
              <input
                type="number"
                min={0}
                className={INPUT_CLASS}
                value={storage.blob.loom_max_store_bytes ?? ""}
                onChange={(e) =>
                  onChange({
                    ...cfg,
                    storage: {
                      ...storage,
                      blob: {
                        ...storage.blob,
                        loom_max_store_bytes: parseIntOpt(e.target.value),
                      },
                    },
                  })
                }
              />
            </div>
          </div>

          {storage.blob.driver === "s3" && (
            <div className="grid gap-3 md:grid-cols-3 rounded-xl border border-border/80 bg-background/85 p-3">
              <div className="space-y-1">
                <label className={LABEL_CLASS}>S3 Endpoint (optional)</label>
                <input
                  className={INPUT_CLASS}
                  value={storage.blob.s3?.endpoint ?? ""}
                  onChange={(e) =>
                    onChange({
                      ...cfg,
                      storage: {
                        ...storage,
                        blob: {
                          ...storage.blob,
                          s3: { ...storage.blob.s3, endpoint: e.target.value || undefined },
                        },
                      },
                    })
                  }
                  placeholder="http://127.0.0.1:9000"
                />
              </div>
              <div className="space-y-1">
                <label className={LABEL_CLASS}>Bucket</label>
                <input
                  className={INPUT_CLASS}
                  value={storage.blob.s3?.bucket ?? ""}
                  onChange={(e) =>
                    onChange({
                      ...cfg,
                      storage: {
                        ...storage,
                        blob: {
                          ...storage.blob,
                          s3: { ...storage.blob.s3, bucket: e.target.value || undefined },
                        },
                      },
                    })
                  }
                />
              </div>
              <div className="space-y-1">
                <label className={LABEL_CLASS}>Region</label>
                <input
                  className={INPUT_CLASS}
                  value={storage.blob.s3?.region ?? ""}
                  onChange={(e) =>
                    onChange({
                      ...cfg,
                      storage: {
                        ...storage,
                        blob: {
                          ...storage.blob,
                          s3: { ...storage.blob.s3, region: e.target.value || undefined },
                        },
                      },
                    })
                  }
                  placeholder="us-east-1"
                />
              </div>
              <div className="space-y-1">
                <label className={LABEL_CLASS}>Access Key Env Var</label>
                <input
                  className={INPUT_CLASS}
                  value={storage.blob.s3?.access_key_env ?? ""}
                  onChange={(e) =>
                    onChange({
                      ...cfg,
                      storage: {
                        ...storage,
                        blob: {
                          ...storage.blob,
                          s3: { ...storage.blob.s3, access_key_env: e.target.value || undefined },
                        },
                      },
                    })
                  }
                />
              </div>
              <div className="space-y-1">
                <label className={LABEL_CLASS}>Secret Key Env Var</label>
                <input
                  className={INPUT_CLASS}
                  value={storage.blob.s3?.secret_key_env ?? ""}
                  onChange={(e) =>
                    onChange({
                      ...cfg,
                      storage: {
                        ...storage,
                        blob: {
                          ...storage.blob,
                          s3: { ...storage.blob.s3, secret_key_env: e.target.value || undefined },
                        },
                      },
                    })
                  }
                />
              </div>
            </div>
          )}

          {/* Loom GC */}
          <div className="space-y-3 border-t border-border/70 pt-3">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <div className="text-sm font-medium text-foreground">Loom Garbage Collection</div>
                <p className="text-xs text-muted-foreground">
                  {loomStats
                    ? `${formatBytes(loomStats.bytes)} / ${formatBytes(loomStats.max_store_bytes)} · ${loomStats.artifacts} artifacts · ${loomStats.blobs} blobs${loomStats.pinned_artifacts > 0 ? ` · ${loomStats.pinned_artifacts} pinned` : ""}`
                    : "Reclaim unreachable Loom tool artifacts while preserving live turn/message roots and recent grace-window entries."}
                </p>
              </div>
              {client && (
                <div className="flex flex-wrap items-center gap-2">
                  <GlassButton
                    type="button"
                    size="sm"
                    icon={<RefreshCw aria-hidden="true" />}
                    iconPosition="start"
                    disabled={loomBusy}
                    onClick={() => void refreshLoomStats()}
                  >
                    Refresh
                  </GlassButton>
                  <GlassButton
                    type="button"
                    size="sm"
                    disabled={loomBusy}
                    onClick={() => void handleRunLoomGC(true)}
                  >
                    Preview GC
                  </GlassButton>
                  <GlassButton
                    type="button"
                    size="sm"
                    icon={<Trash2 aria-hidden="true" />}
                    iconPosition="start"
                    disabled={loomBusy}
                    onClick={() => void handleRunLoomGC(false)}
                  >
                    Run GC
                  </GlassButton>
                </div>
              )}
            </div>

            <div className="grid gap-3 md:grid-cols-4 items-end">
              <div className="pb-1">
                <Switch
                  size="sm"
                  label="Automatic GC"
                  checked={!(loomGC.disabled ?? false)}
                  onChange={(checked) => updateLoomGC({ disabled: !checked })}
                />
              </div>
              <div className="space-y-1.5">
                <label htmlFor="loom-trigger-ratio" className={LABEL_CLASS}>
                  GC Trigger Ratio ({Math.round((loomGC.trigger_ratio ?? 0.8) * 100)}%)
                </label>
                <input
                  id="loom-trigger-ratio"
                  type="number"
                  step="0.05"
                  min={0.05}
                  max={0.99}
                  className={INPUT_CLASS}
                  placeholder="0.80"
                  value={loomGC.trigger_ratio ?? ""}
                  onChange={(e) =>
                    updateLoomGC({ trigger_ratio: parseFloatOpt(e.target.value) })
                  }
                />
              </div>
              <div className="space-y-1.5">
                <label htmlFor="loom-target-ratio" className={LABEL_CLASS}>
                  GC Target Ratio ({Math.round((loomGC.target_ratio ?? 0.6) * 100)}%)
                </label>
                <input
                  id="loom-target-ratio"
                  type="number"
                  step="0.05"
                  min={0.01}
                  max={0.98}
                  className={INPUT_CLASS}
                  placeholder="0.60"
                  value={loomGC.target_ratio ?? ""}
                  onChange={(e) =>
                    updateLoomGC({ target_ratio: parseFloatOpt(e.target.value) })
                  }
                />
              </div>
              <div className="space-y-1.5">
                <label htmlFor="loom-grace-hours" className={LABEL_CLASS}>
                  GC Grace Period (Hours)
                </label>
                <input
                  id="loom-grace-hours"
                  type="number"
                  min={1}
                  max={8760}
                  className={INPUT_CLASS}
                  placeholder="1"
                  value={loomGC.grace_hours ?? ""}
                  onChange={(e) =>
                    updateLoomGC({ grace_hours: parseIntOpt(e.target.value) })
                  }
                />
              </div>
            </div>

            {loomStatus && <p className="text-xs text-muted-foreground">{loomStatus}</p>}
          </div>
        </div>
      </section>
    </div>
  );
}
