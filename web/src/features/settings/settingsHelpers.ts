import type {
  ConfigView,
  ModelBehaviorConfig,
  ModelCapabilities,
  ModelMetadataConfig,
  ModelSamplingConfig,
  ProviderConfig,
} from "@/client/types";

export const EMBEDDING_CAPABLE_PROVIDER_TYPES = new Set([
  "openai-compatible",
  "openrouter",
  "grok",
  "xai",
]);

export const SAMPLING_FIELDS: Array<{
  key: keyof ModelSamplingConfig;
  min: number;
  max?: number;
  step: string;
  hint: string;
}> = [
  { key: "temperature", min: 0, step: "any", hint: "0 selects the most likely token" },
  { key: "top_p", min: 0, max: 1, step: "any", hint: "1 disables cumulative probability filtering" },
  { key: "top_k", min: 0, step: "1", hint: "0 disables top-K limit" },
  { key: "min_p", min: 0, max: 1, step: "any", hint: "0 disables minimum probability filtering" },
  { key: "repetition_penalty", min: 0.01, step: "any", hint: "1 disables repetition suppression (> 0)" },
  { key: "presence_penalty", min: -2, max: 2, step: "any", hint: "0 disables presence penalty (-2..2)" },
  { key: "frequency_penalty", min: -2, max: 2, step: "any", hint: "0 disables frequency penalty (-2..2)" },
];

export function parseIntOpt(raw: string): number | undefined {
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  const parsed = Number(trimmed);
  return Number.isFinite(parsed) ? Math.trunc(parsed) : undefined;
}

export function parseFloatOpt(raw: string): number | undefined {
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  const parsed = Number(trimmed);
  return Number.isFinite(parsed) ? parsed : undefined;
}

export function formatBytes(bytes: number): string {
  const mib = 1 << 20;
  if (bytes >= mib) {
    return `${(bytes / mib).toFixed(1)} MiB`;
  }
  if (bytes >= 1 << 10) {
    return `${(bytes / (1 << 10)).toFixed(1)} KiB`;
  }
  return `${bytes} B`;
}

export function uniqueId(base: string, existing: string[]): string {
  if (!existing.includes(base)) return base;
  let i = 2;
  while (existing.includes(`${base}-${i}`)) i++;
  return `${base}-${i}`;
}

export function parseACPEnvironment(raw: string): Record<string, string> | undefined {
  const entries: Array<[string, string]> = [];
  for (const line of raw.split(/\r?\n/)) {
    const separator = line.indexOf("=");
    if (separator < 0) continue;
    const key = line.slice(0, separator).trim();
    if (key) entries.push([key, line.slice(separator + 1)]);
  }
  return entries.length ? Object.fromEntries(entries) : undefined;
}

export function stripProviderPrefix(modelId: string, prefix?: string): string {
  const cleanPrefix = (prefix ?? "").trim();
  if (cleanPrefix && modelId.startsWith(`${cleanPrefix}/`)) {
    return modelId.slice(cleanPrefix.length + 1);
  }
  return modelId;
}

export function findOwningProvider(
  prefixedId: string,
  providers: ProviderConfig[],
): { providerIndex: number; upstreamId: string } | null {
  const slash = prefixedId.indexOf("/");
  if (slash <= 0) return null;
  const prefix = prefixedId.slice(0, slash);
  const upstreamId = prefixedId.slice(slash + 1);
  if (!upstreamId) return null;
  const providerIndex = providers.findIndex((p) => (p.prefix || p.id) === prefix);
  if (providerIndex < 0) return null;
  return { providerIndex, upstreamId };
}

export function cleanMetadata(meta: ModelMetadataConfig): ModelMetadataConfig | undefined {
  const caps: ModelCapabilities | undefined = meta.capabilities
    ? { ...meta.capabilities }
    : undefined;
  if (caps) {
    if (caps.tool_calling === undefined) delete caps.tool_calling;
    if (caps.reasoning === undefined) delete caps.reasoning;
  }
  const hasCaps = Boolean(caps && Object.keys(caps).length > 0);
  const next: ModelMetadataConfig = {
    ...(meta.context_length && meta.context_length > 0 ? { context_length: meta.context_length } : {}),
    ...(meta.max_output_tokens && meta.max_output_tokens > 0
      ? { max_output_tokens: meta.max_output_tokens }
      : {}),
    ...(hasCaps ? { capabilities: caps } : {}),
  };
  return Object.keys(next).length > 0 ? next : undefined;
}

export function cleanSampling(
  sampling: ModelSamplingConfig | undefined,
): ModelSamplingConfig | undefined {
  if (!sampling) return undefined;
  const next: ModelSamplingConfig = {};
  for (const field of SAMPLING_FIELDS) {
    const val = sampling[field.key];
    if (typeof val === "number" && Number.isFinite(val)) {
      next[field.key] = val;
    }
  }
  return Object.keys(next).length > 0 ? next : undefined;
}

export function cleanBehavior(b: ModelBehaviorConfig): ModelBehaviorConfig | undefined {
  const sampling = cleanSampling(b.sampling);
  const next: ModelBehaviorConfig = {
    ...(b.output_limit && b.output_limit > 0 ? { output_limit: b.output_limit } : {}),
    ...(b.output_token_field === "max_tokens" ? { output_token_field: "max_tokens" } : {}),
    ...(b.allow_missing_finish_reason ? { allow_missing_finish_reason: true } : {}),
    ...(sampling ? { sampling } : {}),
  };
  return Object.keys(next).length > 0 ? next : undefined;
}

export function getIncompleteConfigReason(cfg: ConfigView): string | null {
  for (const [name, group] of Object.entries(cfg.llm.model_groups ?? {})) {
    const seen = new Set<string>();
    for (const c of group.candidates) {
      if (!c.model.trim() || !c.model.includes("/") || c.model.startsWith("group:")) return `Select a provider model in group:${name}.`;
      if (seen.has(c.model)) return `Choose distinct models for group:${name}.`;
      seen.add(c.model);
      if (c.timeout && !/^(?:\d+(?:\.\d+)?(?:ms|s|m|h))+$/.test(c.timeout)) return "Enter a timeout like 30s or 2m.";
    }
  }
  const env = (name?: string) => /^[A-Za-z_][A-Za-z0-9_]*$/.test(name ?? "");
  for (const server of cfg.tools?.mcp_servers ?? []) {
    if (!server.id.trim()) return "Enter an MCP server ID to auto-save.";
    if (server.transport === "stdio") {
      if (server.enabled && !server.command?.trim()) return "Enter an MCP command to auto-save.";
      if (Object.entries(server.env ?? {}).some(([k,v]) => !env(k) || v === "$")) return "Enter a valid process variable name.";
      continue;
    }
    if (server.enabled && !server.url?.trim()) return "Enter an MCP endpoint to auto-save.";
    const a = server.auth;
    if (!a || a.type === "none") continue;
    const secure = (value?: string) => {
      try {
        const url = new URL(value ?? "");
        return url.protocol === "https:" && !url.search && !url.hash && !url.username && !url.password;
      } catch { return false; }
    };
    if (!secure(server.url)) return "Use an HTTPS endpoint without credentials, query or fragment for MCP authentication.";
    if (a.type === "oauth") {
      if (a.issuer && (!secure(a.issuer) || /[?#\\\s]/.test(a.issuer))) return "Enter a valid HTTPS issuer or leave it empty for discovery.";
      if (a.client_id && (a.client_id !== a.client_id.trim() || a.client_id.length > 1024)) return "Enter a valid public client ID or leave it empty for registration.";
    }
    if (a.source !== "keyring" && ((a.type === "bearer" && !env(a.token_env)) ||
      (a.type === "basic" && (!env(a.username_env) || !env(a.password_env))))) return "Enter valid MCP environment variable names.";
    if (a.type === "headers") {
      const names = a.source === "keyring" ? a.header_names ?? [] : Object.keys(a.headers_env ?? {});
      const canonical = names.map(name => name.toLowerCase().replaceAll("_", "-"));
      if (names.length > 32 || new Set(canonical).size !== names.length ||
        canonical.some(name => /^(mcp-|proxy-|content-|sec-|x-forwarded-)|^(authorization|cookie|host|connection|accept|origin|last-event-id|transfer-encoding|upgrade|trailer|te|expect|forwarded|referer|accept-encoding|user-agent)$/.test(name))) {
        return "Use up to 32 distinct, non-reserved MCP header names.";
      }
      if (!names.length || names.some(name => !/^[a-z0-9][a-z0-9_-]*$/i.test(name)) ||
        Object.values(a.headers_env ?? {}).some(v => !env(v))) return "Complete the MCP header names and credential references.";
    }
  }
  if (cfg.asr?.enabled) {
    const hasEndpoint = Boolean(cfg.asr.provider_id?.trim() || cfg.asr.base_url?.trim());
    if (!hasEndpoint) {
      return "Select a Provider or enter a Base URL for ASR to auto-save.";
    }
    if (!cfg.asr.model?.trim()) {
      return "Select an ASR model to auto-save.";
    }
  }
  if (cfg.embeddings.enabled) {
    const hasEndpoint = Boolean(cfg.embeddings.provider_id?.trim() || cfg.embeddings.base_url?.trim());
    if (!hasEndpoint) {
      return "Select a Provider or enter a Base URL for Embeddings to auto-save.";
    }
    if (!cfg.embeddings.model?.trim() || !(cfg.embeddings.dimensions && cfg.embeddings.dimensions >= 1)) {
      return "Set Embeddings model and positive dimensions to auto-save.";
    }
  }
  return null;
}
