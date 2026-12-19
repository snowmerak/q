import { useState } from "react";
import { RefreshCw } from "lucide-react";
import type { QClient } from "@/client/api";
import type { ProviderEnvironmentConfig } from "@/client/types";
import { GlassButton } from "@/components/liquid-glass";
import { INPUT_CLASS, LABEL_CLASS, SECTION_CARD_CLASS } from "./settingsStyles";

export function ProviderCredentialsSettings({
  value,
  client,
  onChange,
}: {
  value?: ProviderEnvironmentConfig;
  client?: QClient;
  onChange: (next: ProviderEnvironmentConfig) => void;
}) {
  const [reloading, setReloading] = useState(false);
  const [status, setStatus] = useState("");
  const [error, setError] = useState("");

  const handleReload = async () => {
    if (!client || reloading) return;
    setReloading(true);
    setStatus("");
    setError("");
    try {
      const result = await client.reloadProviderEnvironment();
      const loaded = result.loaded.length
        ? `Reloaded ${result.loaded.join(", ")}.`
        : "No referenced variables were provided.";
      const missing = result.missing.length
        ? ` Still inherited: ${result.missing.join(", ")}.`
        : "";
      setStatus(loaded + missing);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setReloading(false);
    }
  };

  return (
    <section className={SECTION_CARD_CLASS}>
      <div className="space-y-1">
        <h2 className="text-base font-semibold text-foreground">Provider credentials</h2>
        <p className="text-xs text-muted-foreground">
          Reload API keys referenced by <code>api_key_env</code> without restarting Q. Configure{" "}
          <code>provider_environment</code> below (the command must print a JSON object of variable
          names to string values). On Windows, leaving the command empty reads the current user
          environment block.
        </p>
      </div>
      <div className="grid gap-3 sm:grid-cols-[12rem_1fr]">
        <label className={LABEL_CLASS}>
          Shell
          <input
            className={INPUT_CLASS}
            value={value?.shell ?? ""}
            placeholder="/bin/sh"
            onChange={(e) => onChange({ ...value, shell: e.target.value })}
          />
        </label>
        <label className={LABEL_CLASS}>
          Command
          <input
            className={INPUT_CLASS}
            value={value?.command ?? ""}
            placeholder="Prints JSON map of environment variables"
            onChange={(e) => onChange({ ...value, command: e.target.value })}
          />
        </label>
      </div>
      <div className="flex flex-wrap items-center gap-3">
        <GlassButton
          type="button"
          size="sm"
          disabled={!client || reloading}
          icon={<RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />}
          iconPosition="start"
          onClick={() => void handleReload()}
        >
          {reloading ? "Reloading…" : "Reload credentials"}
        </GlassButton>
        {status && <p className="text-xs text-muted-foreground">{status}</p>}
        {error && (
          <p role="alert" className="text-xs text-destructive">
            {error}
          </p>
        )}
      </div>
    </section>
  );
}
