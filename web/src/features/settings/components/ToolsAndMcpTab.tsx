import { useState } from "react";
import type { QClient } from "@/client/api";
import { MCPServerAuth, useMCPStatus } from "./MCPServerAuth";
import { Plus, Trash2 } from "lucide-react";
import type { ApprovalMode, ConfigView, MCPServerConfig } from "@/client/types";
import { GlassButton } from "@/components/liquid-glass";
import { Switch } from "@/components/liquid-glass/controls/Switch";
import { parseIntOpt } from "../settingsHelpers";
import {
  INNER_PANEL_CLASS,
  INPUT_CLASS,
  LABEL_CLASS,
  SECTION_CARD_CLASS,
  SELECT_CLASS,
  TEXTAREA_CLASS,
} from "./settingsStyles";

export function ToolsAndMcpTab({
  client,
  saved = false,
  cfg,
  onChange,
}: {
  client?: QClient;
  saved?: boolean;
  cfg: ConfigView;
  onChange: (next: ConfigView) => void;
}) {
  const [newToolName, setNewToolName] = useState("");
  const [newToolMode, setNewToolMode] = useState<ApprovalMode>("request");

  const tools = cfg.tools;
  const mcp = useMCPStatus(client, saved && Boolean(tools.mcp_servers?.length));
  const overrides = tools.tool_overrides ?? {};
  const drivers = tools.browser_control.drivers ?? {};

  const updateTools = (patch: Partial<ConfigView["tools"]>) =>
    onChange({ ...cfg, tools: { ...tools, ...patch } });

  const updateDriver = (
    name: "cdp-q-driver" | "ego-browser",
    patch: { command?: string; args?: string[] },
  ) => {
    const cur = drivers[name] ?? {};
    updateTools({
      browser_control: {
        ...tools.browser_control,
        drivers: { ...drivers, [name]: { ...cur, ...patch } },
      },
    });
  };

  return (
    <section className={SECTION_CARD_CLASS}>
      <div>
        <h2 className="text-base font-semibold text-foreground">
          Tools, Browser Control &amp; MCP
        </h2>
        <p className="mt-0.5 text-xs text-muted-foreground">
          Manage approval gate policies, optional directory restrictions, browser automation drivers, and external MCP servers.
        </p>
      </div>

      <div className="grid gap-4 md:grid-cols-3">
        <div className="space-y-1.5">
          <label htmlFor="approval-mode" className={LABEL_CLASS}>
            Tool Approval Mode
          </label>
          <select
            id="approval-mode"
            className={SELECT_CLASS}
            value={tools.approval_mode}
            onChange={(e) => updateTools({ approval_mode: e.target.value as ApprovalMode })}
          >
            <option value="bypass">bypass</option>
            <option value="auto-detection">auto-detection</option>
            <option value="request">request</option>
          </select>
        </div>
        <div className="space-y-1.5">
          <label htmlFor="tools-timeout" className={LABEL_CLASS}>
            Command Timeout (ms)
          </label>
          <input
            id="tools-timeout"
            type="number"
            min={0}
            className={INPUT_CLASS}
            value={tools.command_timeout_ms ?? ""}
            onChange={(e) => updateTools({ command_timeout_ms: parseIntOpt(e.target.value) })}
          />
        </div>
        <div className="space-y-1.5">
          <label htmlFor="tools-max-rounds" className={LABEL_CLASS}>
            Max Tool Rounds
          </label>
          <input
            id="tools-max-rounds"
            type="number"
            min={1}
            max={1000}
            className={INPUT_CLASS}
            placeholder="120"
            value={tools.max_tool_rounds ?? ""}
            onChange={(e) => updateTools({ max_tool_rounds: parseIntOpt(e.target.value) })}
          />
        </div>
      </div>

      <div className="space-y-1.5">
        <label htmlFor="tools-roots" className={LABEL_CLASS}>
          Allowed File Roots (optional — leave empty for full system access)
        </label>
        <textarea
          id="tools-roots"
          className={`${TEXTAREA_CLASS} min-h-[76px]`}
          value={(tools.allowed_roots ?? []).join("\n")}
          onChange={(e) => {
            const roots = e.target.value
              .split("\n")
              .map((s) => s.trim())
              .filter(Boolean);
            updateTools({ allowed_roots: roots.length > 0 ? roots : undefined });
          }}
          placeholder="Leave empty to allow access anywhere on the system, or list specific directories (one per line) to restrict access"
        />
      </div>

      {/* Per-tool approval overrides */}
      <div className="space-y-2.5 border-t border-border/70 pt-4">
        <span className={LABEL_CLASS}>Per-Tool Approval Overrides</span>
        <div className="flex flex-wrap items-center gap-2">
          <input
            className={`${INPUT_CLASS} w-52`}
            placeholder="Tool name (e.g. read_file)"
            aria-label="Override tool name"
            value={newToolName}
            onChange={(e) => setNewToolName(e.target.value)}
          />
          <select
            className="flex h-9 rounded-xl border border-border/80 bg-background px-3 text-sm text-foreground outline-none focus-visible:ring-2 focus-visible:ring-ring"
            aria-label="Override approval mode"
            value={newToolMode}
            onChange={(e) => setNewToolMode(e.target.value as ApprovalMode)}
          >
            <option value="bypass">bypass</option>
            <option value="auto-detection">auto-detection</option>
            <option value="request">request</option>
          </select>
          <GlassButton
            type="button"
            size="sm"
            icon={<Plus aria-hidden="true" />}
            iconPosition="start"
            onClick={() => {
              const name = newToolName.trim();
              if (!name) return;
              updateTools({ tool_overrides: { ...overrides, [name]: newToolMode } });
              setNewToolName("");
            }}
          >
            Set Override
          </GlassButton>
        </div>
        {Object.entries(overrides).length > 0 && (
          <div className="grid gap-2 md:grid-cols-2">
            {Object.entries(overrides).map(([name, mode]) => (
              <div
                key={name}
                className="flex items-center justify-between gap-2 rounded-xl border border-border/80 bg-background/85 px-3 py-1.5 text-xs"
              >
                <span className="font-mono text-foreground">{name}</span>
                <div className="flex items-center gap-1.5">
                  <select
                    aria-label={`Approval mode for ${name}`}
                    className="h-7 rounded-lg border border-border/80 bg-background px-2 text-xs text-foreground"
                    value={mode}
                    onChange={(e) =>
                      updateTools({
                        tool_overrides: { ...overrides, [name]: e.target.value as ApprovalMode },
                      })
                    }
                  >
                    <option value="bypass">bypass</option>
                    <option value="auto-detection">auto-detection</option>
                    <option value="request">request</option>
                  </select>
                  <GlassButton
                    type="button"
                    size="sm"
                    aria-label={`Remove override ${name}`}
                    className="h-7 w-7 px-0 text-destructive"
                    onClick={() => {
                      const next = { ...overrides };
                      delete next[name];
                      updateTools({ tool_overrides: Object.keys(next).length ? next : undefined });
                    }}
                  >
                    <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                  </GlassButton>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Browser control */}
      <div className="space-y-3 border-t border-border/70 pt-4">
        <div className="grid gap-4 md:grid-cols-2 items-end">
          <div className="pb-1">
            <Switch
              size="md"
              label="Browser Control Enabled"
              checked={tools.browser_control.enabled}
              onChange={(checked) =>
                updateTools({
                  browser_control: { ...tools.browser_control, enabled: checked },
                })
              }
            />
          </div>
          <div className="space-y-1.5">
            <label htmlFor="browser-preferred" className={LABEL_CLASS}>
              Preferred Browser Driver
            </label>
            <select
              id="browser-preferred"
              className={SELECT_CLASS}
              value={tools.browser_control.preferred}
              onChange={(e) =>
                updateTools({
                  browser_control: {
                    ...tools.browser_control,
                    preferred: e.target.value as "cdp-q-driver" | "ego-browser",
                  },
                })
              }
            >
              <option value="cdp-q-driver">cdp-q-driver (built-in)</option>
              <option value="ego-browser">ego-browser</option>
            </select>
          </div>
        </div>
        <div className="grid gap-3 md:grid-cols-2">
          {(["cdp-q-driver", "ego-browser"] as const).map((drv) => (
            <div key={drv} className={INNER_PANEL_CLASS}>
              <div className="font-mono text-xs font-semibold text-foreground">{drv}</div>
              <input
                aria-label={`${drv} command`}
                className={INPUT_CLASS}
                value={drivers[drv]?.command ?? ""}
                onChange={(e) => updateDriver(drv, { command: e.target.value || undefined })}
                placeholder={
                  drv === "cdp-q-driver" ? "(built-in default if empty)" : "ego-browser command"
                }
              />
              <input
                aria-label={`${drv} args`}
                className={INPUT_CLASS}
                value={(drivers[drv]?.args ?? []).join(", ")}
                onChange={(e) => {
                  const args = e.target.value
                    .split(",")
                    .map((s) => s.trim())
                    .filter(Boolean);
                  updateDriver(drv, { args: args.length > 0 ? args : undefined });
                }}
                placeholder="Optional args (comma-separated)"
              />
            </div>
          ))}
        </div>
      </div>

      {/* MCP Servers */}
      <div className="space-y-3 border-t border-border/70 pt-4">
        <div className="flex items-center justify-between gap-2">
          <div>
            <div className="text-sm font-medium text-foreground">MCP Servers</div>
            <p className="text-xs text-muted-foreground">
              Configure external Model Context Protocol stdio or HTTP tool servers.
            </p>
          </div>
          <GlassButton
            type="button"
            size="sm"
            icon={<Plus aria-hidden="true" />}
            iconPosition="start"
            onClick={() => {
              const existing = tools.mcp_servers ?? [];
              const next: MCPServerConfig = {
                id: `mcp-${existing.length + 1}`,
                transport: "stdio",
                enabled: true,
                command: "",
              };
              updateTools({ mcp_servers: [...existing, next] });
            }}
          >
            Add Server
          </GlassButton>
        </div>

        {(tools.mcp_servers ?? []).length === 0 ? (
          <div className="rounded-xl border border-dashed border-border p-3 text-xs text-muted-foreground">
            No MCP servers configured.
          </div>
        ) : (
          <div className="space-y-2.5">
            {(tools.mcp_servers ?? []).map((srv, idx) => {
              const updateSrv = (patch: Partial<MCPServerConfig>) => {
                const nextList = [...(tools.mcp_servers ?? [])];
                nextList[idx] = { ...srv, ...patch };
                updateTools({ mcp_servers: nextList });
              };
              return (
                <div key={idx} className={INNER_PANEL_CLASS}>
                  <div className="grid gap-2 md:grid-cols-4 items-end">
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>Server ID</label>
                      <input
                        className={INPUT_CLASS}
                        value={srv.id}
                        onChange={(e) => updateSrv({ id: e.target.value })}
                        placeholder="filesystem"
                      />
                    </div>
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>Transport</label>
                      <select
                        className={SELECT_CLASS}
                        value={srv.transport}
                        onChange={(e) =>
                          updateSrv({ transport: e.target.value as "stdio" | "http", auth: undefined })
                        }
                      >
                        <option value="stdio">stdio</option>
                        <option value="http">http</option>
                      </select>
                    </div>
                    <div className="flex items-center pb-1">
                      <Switch
                        size="sm"
                        label="Enabled"
                        checked={srv.enabled}
                        onChange={(checked) => updateSrv({ enabled: checked })}
                      />
                    </div>
                    <div className="flex justify-end pb-0.5">
                      <GlassButton
                        type="button"
                        size="sm"
                        aria-label={`Remove MCP server ${srv.id || idx + 1}`}
                        className="h-8 w-8 px-0 text-destructive"
                        onClick={() =>
                          updateTools({
                            mcp_servers: (tools.mcp_servers ?? []).filter((_, i) => i !== idx),
                          })
                        }
                      >
                        <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                      </GlassButton>
                    </div>
                  </div>
                  {srv.transport === "http" ? (
                    <div className="space-y-1">
                      <label className={LABEL_CLASS}>Endpoint URL</label>
                      <input
                        className={INPUT_CLASS}
                        value={srv.url ?? ""}
                        onChange={(e) => updateSrv({ url: e.target.value || undefined })}
                        placeholder="http://127.0.0.1:8090/mcp"
                      />
                    </div>
                  ) : (
                    <div className="grid gap-2 md:grid-cols-2">
                      <div className="space-y-1">
                        <label className={LABEL_CLASS}>Command</label>
                        <input
                          className={INPUT_CLASS}
                          value={srv.command ?? ""}
                          onChange={(e) => updateSrv({ command: e.target.value || undefined })}
                          placeholder="npx"
                        />
                      </div>
                      <div className="space-y-1">
                        <label className={LABEL_CLASS}>Args (comma-separated)</label>
                        <input
                          className={INPUT_CLASS}
                          value={(srv.args ?? []).join(", ")}
                          onChange={(e) => {
                            const args = e.target.value
                              .split(",")
                              .map((s) => s.trim())
                              .filter(Boolean);
                            updateSrv({ args: args.length > 0 ? args : undefined });
                          }}
                          placeholder="-y, @modelcontextprotocol/server-everything"
                        />
                      </div>
                    </div>
                  )}
                  <MCPServerAuth server={srv} update={updateSrv} client={client} saved={saved}
                    status={mcp.servers.find(item => item.id === srv.id)} refresh={mcp.refresh} />
                </div>
              );
            })}
          </div>
        )}
      </div>
    </section>
  );
}
