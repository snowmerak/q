import { useState } from "react";
import { Network } from "lucide-react";
import type { GatewayServerConfig, HealthStatus } from "@/client/types";
import { GlassButton } from "@/components/liquid-glass";
import { Switch } from "@/components/liquid-glass/controls/Switch";
import { INPUT_CLASS, LABEL_CLASS, PILL_MUTED_CLASS, SECTION_CARD_CLASS } from "./settingsStyles";

function hex(bytes: Uint8Array) {
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}

export function GatewaySettings({
  value = { enabled: false, listen_ip: "127.0.0.1", port: 17072, no_auth: false },
  status,
  onChange,
  onCopy,
  copiedUrl,
}: {
  value?: GatewayServerConfig;
  status?: HealthStatus["gateway"];
  onChange: (next: GatewayServerConfig) => void;
  onCopy: (text: string) => void;
  copiedUrl: string;
}) {
  const [draft, setDraft] = useState<{ key: string; hash: string } | null>(null);
  const [error, setError] = useState("");
  const hashes = value.api_key_hashes ?? [];
  const needsKey = !value.no_auth && hashes.length === 0;

  const update = (patch: Partial<GatewayServerConfig>) => {
    const next = { ...value, ...patch };
    if (!next.no_auth && !next.api_key_hashes?.length) next.enabled = false;
    onChange(next);
  };

  const generate = async () => {
    setError("");
    try {
      const key = "q-" + hex(crypto.getRandomValues(new Uint8Array(32)));
      const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(key));
      setDraft({ key, hash: hex(new Uint8Array(digest)) });
    } catch {
      setError("Key generation requires Web Crypto. Open Settings on localhost or HTTPS.");
    }
  };

  const copyField = (text: string) => (
    <div className="flex min-w-0 items-center gap-2">
      <code className="min-w-0 flex-1 select-all break-all text-xs">{text}</code>
      <GlassButton size="sm" type="button" onClick={() => onCopy(text)}>
        {copiedUrl === text ? "Copied" : "Copy"}
      </GlassButton>
    </div>
  );

  return (
    <section className={SECTION_CARD_CLASS}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="flex items-center gap-2 text-base font-semibold text-foreground">
          <Network className="h-4 w-4 text-primary" aria-hidden="true" />
          OpenAI-compatible Gateway
        </h2>
        <span className={PILL_MUTED_CLASS}>
          {status?.error ? "Bind error" : status?.running
            ? status.no_auth ? "Listening · No auth" : "Listening · Bearer auth"
            : "Stopped"}
        </span>
      </div>
      <p className="text-xs text-muted-foreground">
        Share enabled providers for chat completions, responses, embeddings and Decisions. Find decision models at <code>/v1/decisions/models</code>.
        Changes apply live. Use a separate port for each work session.
      </p>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Switch label="Enable Gateway" checked={value.enabled} disabled={needsKey && !value.enabled}
          onChange={(enabled) => update({ enabled })} />
        <Switch label="No authentication (no_auth)" checked={value.no_auth}
          onChange={(no_auth) => update({ no_auth })} />
      </div>
      {value.no_auth ? (
        <p className="rounded-xl border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs">
          Anyone who can reach this port can use your providers and incur charges.
          Keep the listener on 127.0.0.1 unless you trust the network.
          {!hashes.length && value.enabled && " Turning off no_auth without a key stops the gateway."}
        </p>
      ) : (
        <p className="text-xs text-muted-foreground">
          {needsKey ? "Add an API key before enabling the gateway." : "Send the API key as a Bearer token. Revoking the last key stops the gateway."}
        </p>
      )}
      <form key={value.listen_ip + ":" + value.port}
        className="grid items-end gap-3 sm:grid-cols-[1fr_8rem_auto]"
        onSubmit={(event) => {
          event.preventDefault();
          const fields = new FormData(event.currentTarget);
          update({ listen_ip: String(fields.get("ip")).trim(), port: Number(fields.get("port")) });
        }}>
        <label className={LABEL_CLASS}>Listen IP
          <input className={INPUT_CLASS} name="ip" required defaultValue={value.listen_ip} />
        </label>
        <label className={LABEL_CLASS}>Port
          <input className={INPUT_CLASS} name="port" required type="number" min={1} max={65535} defaultValue={value.port} />
        </label>
        <GlassButton type="submit">Apply address</GlassButton>
      </form>
      {status?.error && <p role="alert" className="text-xs text-destructive">{status.error}</p>}
      {status?.running && status.urls?.map((url) => (
        <div key={url} className="rounded-xl border border-border/70 bg-muted/20 px-3 py-2">
          {copyField(url + "/v1")}
        </div>
      ))}
      <div className="space-y-2 border-t border-border/70 pt-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-medium">Gateway API keys ({hashes.length})</h3>
          {!draft && <GlassButton type="button" size="sm" onClick={() => void generate()}>Generate key</GlassButton>}
        </div>
        {error && <p role="alert" className="text-xs text-destructive">{error}</p>}
        {draft && (
          <div className="space-y-2 rounded-xl border border-border/70 bg-muted/20 p-3">
            <p className="text-xs">Copy this key before adding it. Q only saves its hash ({draft.hash.slice(0, 12)}…).</p>
            {copyField(draft.key)}
            <div className="flex gap-2">
              <GlassButton type="button" size="sm" onClick={() => {
                update({ api_key_hashes: [...hashes, draft.hash] });
                setDraft(null);
              }}>Add key</GlassButton>
              <GlassButton type="button" size="sm" onClick={() => setDraft(null)}>Cancel</GlassButton>
            </div>
          </div>
        )}
        {hashes.map((hash) => (
          <div key={hash} className="flex items-center justify-between gap-3">
            <code className="text-xs">SHA-256 · {hash.slice(0, 12)}…</code>
            <GlassButton type="button" size="sm" onClick={() =>
              update({ api_key_hashes: hashes.filter((h) => h !== hash) })
            }>Revoke</GlassButton>
          </div>
        ))}
      </div>
    </section>
  );
}
