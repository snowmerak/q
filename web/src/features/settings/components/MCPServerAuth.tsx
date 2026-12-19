import { useCallback, useEffect, useRef, useState } from "react";
import type { QClient } from "@/client/api";
import type { MCPAuth, MCPServerConfig, MCPStatus } from "@/client/types";
import { GlassButton } from "@/components/liquid-glass";
import { INPUT_CLASS, LABEL_CLASS, SELECT_CLASS, PILL_MUTED_CLASS } from "./settingsStyles";

export function useMCPStatus(client: QClient | undefined, enabled: boolean) {
  const [servers, setServers] = useState<MCPStatus[]>([]);
  const generation = useRef({ id: 0 });
  const refresh = useCallback(async () => {
    const id = ++generation.current.id;
    if (!client || !enabled) return;
    try {
      const next = await client.listMCPServers();
      if (generation.current.id === id) setServers(next.servers);
    } catch {
      if (generation.current.id === id) setServers([]);
    }
  }, [client, enabled]);
  const watching = servers.some(s => ["authorizing", "connecting"].includes(s.state));
  useEffect(() => {
    if (!enabled) return;
    const pending = generation.current;
    const initial = window.setTimeout(refresh, 0);
    const timer = window.setInterval(refresh, watching ? 1200 : 15000);
    return () => {
      pending.id++;
      window.clearTimeout(initial);
      window.clearInterval(timer);
    };
  }, [refresh, enabled, watching]);
  return { servers, refresh };
}

const messages: Record<string, string> = {
  missing_secret: "Save credentials or check the environment variable names.",
  auth_required: "Authentication required. Check your credentials or sign in.",
  access_denied: "Access denied. Check the account and server permissions.",
  insufficient_scope: "Additional access required. Sign in again to approve it.",
  credential_store_unavailable: "Cannot access the OS credential store. Unlock it or use environment variables.",
  oauth_discovery_failed: "Check the MCP URL, issuer, and support for public clients with PKCE S256.",
  oauth_issuer_required: "Choose the issuer for this server, then sign in again.",
  oauth_client_id_required: "This issuer does not offer registration. Enter a public client ID under OAuth settings.",
  oauth_registration_failed: "The issuer could not register Q. Try again or enter a registered public client ID.",
  oauth_browser_failed: "Could not open the browser or start the local callback.",
  oauth_token_failed: "Token exchange or refresh failed. Check the OAuth client and sign in again.",
  connection_failed: "Could not connect. Check the endpoint or command.",
  timeout: "The connection timed out.",
  server_changed: "Server settings changed. Reload settings and try again.",
};

type Props = {
  server: MCPServerConfig;
  update: (patch: Partial<MCPServerConfig>) => void;
  client?: QClient;
  status?: MCPStatus;
  saved: boolean;
  refresh: () => Promise<void>;
};

function Field({ label, value, onChange, placeholder }: {
  label: string; value?: string; onChange: (value: string) => void; placeholder?: string;
}) {
  return <label className="block space-y-1">
    <span className={LABEL_CLASS}>{label}</span>
    <input className={INPUT_CLASS} value={value ?? ""} placeholder={placeholder}
      autoComplete="off" spellCheck={false} onChange={e => onChange(e.target.value)} />
  </label>;
}

function Variables({ server, update }: Pick<Props, "server" | "update">) {
  const entries = Object.entries(server.env ?? {});
  const set = (rows: [string, string][]) => update({ env: rows.length ? Object.fromEntries(rows) : undefined });
  return <div className="space-y-2">
    <p className="text-xs text-muted-foreground">The process inherits Q’s environment. Map variable names here. Existing literal values stay hidden.</p>
    {entries.map(([name, value], i) => {
      const ref = /^\$\{?([A-Za-z_][A-Za-z0-9_]*)\}?$/.exec(value);
      return <div className="grid items-end gap-2 md:grid-cols-[1fr_1fr_auto]" key={i}>
        <Field label="Process variable" value={name} onChange={key => {
          if (key !== name && !Object.hasOwn(server.env ?? {},key) && (ref || value === "$")) {
            set(entries.map((pair, j) => j === i ? [key, value] : pair));
          }
        }} />
        <Field label="Q environment variable" placeholder={value === "$" ? "MCP_TOKEN" : ref ? "" : "Stored value · type to replace"}
          value={ref?.[1]} onChange={v => {
            if (!v || /^[A-Za-z_][A-Za-z0-9_]*$/.test(v)) {
              set(entries.map((pair, j) => j === i ? [name, "$" + v] : pair));
            }
          }} />
        <GlassButton size="sm" type="button" onClick={() => set(entries.filter((_, j) => j !== i))}>Remove</GlassButton>
      </div>;
    })}
    <GlassButton type="button" size="sm" disabled={entries.some(([k]) => !k)}
      onClick={() => set([...entries, ["", "$"]])}>Add environment reference</GlassButton>
  </div>;
}

function HeaderFields({ auth, change }: {auth: MCPAuth; change: (a: MCPAuth) => void}) {
  const stored = auth.source === "keyring";
  const rows: [string,string][] = stored ? (auth.header_names ?? []).map(k => [k, ""]) : Object.entries(auth.headers_env ?? {});
  const set = (next: [string,string][]) => change(stored
    ? { ...auth, header_names: next.map(([k]) => k) }
    : { ...auth, headers_env: Object.fromEntries(next) });
  return <div className="space-y-2">
    {rows.map(([name, ref], i) => <div key={i} className="flex flex-wrap items-end gap-2">
      <div className="min-w-40 flex-1"><Field label="Header name" value={name} onChange={k => {
        if (!rows.some(([key], j) => i !== j && key.toLowerCase() === k.toLowerCase())) {
          set(rows.map((pair, j) => j === i ? [k, ref] : pair));
        }
      }} /></div>
      {!stored && <div className="min-w-40 flex-1"><Field label="Environment variable" value={ref} onChange={v => {
        set(rows.map((pair, j) => j === i ? [name, v] : pair));
      }} /></div>}
      {rows.length > 1 && <GlassButton type="button" size="sm" onClick={() => set(rows.filter((_,j) => j !== i))}>Remove</GlassButton>}
    </div>)}
    <GlassButton type="button" size="sm" disabled={rows.some(([name]) => !name) || rows.length >= 32}
      onClick={() => set([...rows, ["", ""]])}>Add header</GlassButton>
  </div>;
}

type Action = Parameters<QClient["mcpAction"]>[1];

function MCPActions({ server, client, status, saved, refresh }: Props) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [values, setValues] = useState<Record<string,string>>({});
  const auth = server.auth;
  const stored = auth?.source === "keyring";
  const oauth = auth?.type === "oauth";
  const signingIn = status?.state === "authorizing";
  const fields = auth?.type === "basic" ? ["username", "password"] : auth?.type === "headers" ? auth.header_names ?? [] : ["token"];
  const disabled = !client || !saved || busy;
  const run = async (action: Action) => {
    if (disabled) return;
    setBusy(true);
    setError("");
    try {
      await client.mcpAction(server, action, action === "credentials" ? values : undefined);
      setValues({});
    } catch (e) {
      const code = e && typeof e === "object" && "code" in e ? String(e.code) : "";
      setError(messages[code] ?? "Could not update this MCP server. Check that the settings were saved locally.");
    } finally {
      await refresh();
      setBusy(false);
    }
  };
  return <div className="space-y-2">
    {stored && <>
      <p className="text-xs text-muted-foreground">Credentials are stored separately in the OS credential store. Changing the server ID, URL or authentication settings clears the previous credentials.</p>
      <div className="grid gap-2 md:grid-cols-2">
        {fields.map(k => <label key={k} className="space-y-1">
          <span className={LABEL_CLASS}>{k === "token" ? "Bearer token" : k}</span>
          <input type="password" autoComplete="new-password" className={INPUT_CLASS}
            value={Object.hasOwn(values,k) ? values[k] : ""} onChange={e => setValues({ ...values, [k]: e.target.value })}
            placeholder="Enter to save or replace" />
        </label>)}
      </div>
    </>}
    <div className="flex flex-wrap items-center gap-2">
      <span role="status" className={PILL_MUTED_CLASS}>{!saved ? "Save settings first" : !status ? "Status unavailable" :
        status.state === "connected" ? `Connected · ${status.tools} tools` : status.state.replaceAll("_", " ")}</span>
      {stored && <GlassButton type="button" size="sm" disabled={disabled || fields.some(k => !Object.hasOwn(values,k) || !values[k])}
        onClick={() => void run("credentials")}>Save credentials</GlassButton>}
      {oauth && server.enabled && <GlassButton type="button" size="sm" disabled={disabled}
        onClick={() => void run(signingIn ? "cancel" : "login")}>{signingIn ? "Cancel sign-in" : "Sign in"}</GlassButton>}
      {server.enabled && !signingIn && <GlassButton type="button" size="sm" disabled={disabled} onClick={() => void run("reconnect")}>Reconnect</GlassButton>}
      {(stored || oauth) && !signingIn && <GlassButton type="button" size="sm" disabled={disabled}
        onClick={() => void run("logout")}>{oauth ? "Sign out" : "Delete credentials"}</GlassButton>}
    </div>
    {saved && signingIn && status.scopes?.length ? <p className="text-xs text-muted-foreground">Requested permissions · {status.scopes.join(", ")}</p> : null}
    {saved && status?.memory_only && <p className="text-xs text-amber-600">OS storage unavailable. This sign-in lasts only for this session.</p>}
    {saved && status?.error && <p className="text-xs text-muted-foreground">{messages[status.error] ?? "Check the server settings."} {status.scopes?.join(", ")}</p>}
    {error && <p role="alert" className="text-xs text-destructive">{error}</p>}
  </div>;
}

export function MCPServerAuth(props: Props) {
  const { server, update } = props;
  const a = server.auth ?? { type: "none" };
  const issuers = props.saved && !a.issuer ? props.status?.issuers : undefined;
  const change = (auth: MCPAuth) => update({ auth: auth.type === "none" ? undefined : auth });
  const select = (type: MCPAuth["type"], source: "env" | "keyring" = "keyring") => {
    if (type === "none" || type === "oauth") change({ type });
    else if (type === "headers") change(source === "env" ? { type, source, headers_env: { "X-API-Key": "" } } :
      { type, source, header_names: ["X-API-Key"] });
    else change({ type, source });
  };
  return <div className="space-y-3 border-t border-border/60 pt-3">
    {server.transport === "stdio" ? <Variables {...props} /> : <>
      <div className="grid gap-2 md:grid-cols-2">
        <label className="space-y-1">
          <span className={LABEL_CLASS}>Authentication</span>
          <select className={SELECT_CLASS} value={a.type} onChange={e => select(e.target.value as MCPAuth["type"])}>
            <option value="none">None</option>
            <option value="bearer">Bearer token</option>
            <option value="headers">API key / custom headers</option>
            <option value="basic">Basic</option>
            <option value="oauth">OAuth · PKCE</option>
          </select>
        </label>
        {a.type !== "none" && a.type !== "oauth" && <label className="space-y-1">
          <span className={LABEL_CLASS}>Credential source</span>
          <select className={SELECT_CLASS} value={a.source ?? "env"} onChange={e => select(a.type, e.target.value as "env" | "keyring")}>
            <option value="keyring">OS credential store</option>
            <option value="env">Environment variables</option>
          </select>
        </label>}
      </div>
      {a.type === "headers" && <HeaderFields auth={a} change={change} />}
      {a.type === "bearer" && a.source !== "keyring" && <Field label="Token environment variable" value={a.token_env}
        placeholder="Q_SEARCH_TOKEN" onChange={token_env => change({ ...a, token_env })} />}
      {a.type === "basic" && a.source !== "keyring" && <div className="grid gap-2 md:grid-cols-2">
        <Field label="Username environment variable" value={a.username_env} onChange={username_env => change({ ...a, username_env })} />
        <Field label="Password environment variable" value={a.password_env} onChange={password_env => change({ ...a, password_env })} />
      </div>}
      {a.type === "oauth" && <>
        <p className="text-xs text-muted-foreground">Sign in to discover the issuer and register Q automatically. The browser will open on this computer.</p>
        {issuers?.length ? <label className="block space-y-1">
          <span className={LABEL_CLASS}>Choose an issuer</span>
          <select className={SELECT_CLASS} value="" onChange={e => change({ ...a, issuer: e.target.value })}>
            <option value="" disabled>Select the authorization server</option>
            {issuers.map(issuer => <option value={issuer} key={issuer}>{issuer}</option>)}
          </select>
        </label> : null}
        <details open={Boolean(a.issuer || a.client_id || props.status?.error === "oauth_client_id_required" || props.status?.error === "oauth_registration_failed")}>
          <summary className="cursor-pointer text-xs font-medium">OAuth settings (optional)</summary>
          <div className="mt-2 grid gap-2 md:grid-cols-2">
            <Field label="Issuer URL" value={a.issuer} placeholder="Discover automatically" onChange={issuer => change({ ...a, issuer: issuer || undefined })} />
            <Field label="Public client ID" value={a.client_id} placeholder="Register automatically" onChange={client_id => change({ ...a, client_id: client_id || undefined })} />
          </div>
          <p className="mt-2 text-xs text-muted-foreground">For manual registration, use a public client with PKCE S256 and a dynamic loopback port at http://127.0.0.1:PORT/mcp/callback.</p>
        </details>
      </>}
    </>}
    <MCPActions {...props} key={JSON.stringify([server.id,server.transport,server.url,server.auth])} />
  </div>;
}
