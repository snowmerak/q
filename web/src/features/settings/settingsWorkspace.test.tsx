import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { QClient } from "@/client/api";
import type { ConfigView, HealthStatus, ModelInfo, UsageSummary } from "@/client/types";
import { AsrTab } from "./components/AsrTab";
import { EmbeddingsTab } from "./components/EmbeddingsTab";
import { ModelBehaviorTab } from "./components/ModelBehaviorTab";
import { ModelGroups } from "./components/ModelGroups";
import { ModelsAndRolesTab } from "./components/ModelsAndRolesTab";
import { ProvidersTab } from "./components/ProvidersTab";
import { RawJsonTab } from "./components/RawJsonTab";
import { StorageAndServerTab } from "./components/StorageAndServerTab";
import { ToolsAndMcpTab } from "./components/ToolsAndMcpTab";
import { UsageTab } from "./components/UsageTab";
import {
  cleanBehavior,
  cleanMetadata,
  cleanSampling,
  findOwningProvider,
  formatBytes,
  getIncompleteConfigReason,
  parseACPEnvironment,
  stripProviderPrefix,
  uniqueId,
} from "./settingsHelpers";
import { SettingsWorkspace } from "./SettingsWorkspace";

const sampleCfg: ConfigView = {
  version: 2,
  server: {
    listen: "127.0.0.1:17070",
    open_browser: false,
    mobile_web: {
      enabled: true,
      listen_ip: "127.0.0.1",
      port: 17071,
    },
  },
  storage: {
    rdb: { driver: "sqlite", sqlite_path: "q.sqlite" },
    search: { driver: "bleve" },
    blob: { driver: "local", loom_gc: { trigger_ratio: 0.8, target_ratio: 0.6, grace_hours: 1 } },
  },
  llm: {
    providers: [
      {
        id: "openai",
        type: "openai-compatible",
        prefix: "openai",
        enabled: true,
        base_url: "https://api.openai.com/v1",
        api_key_env: "OPENAI_API_KEY",
      },
    ],
    roles: {
      chat_model: "openai/gpt-4.1",
    },
  },
  decisions: {
    providers: [],
    models: [],
  },
  embeddings: {
    enabled: true,
    provider_id: "openai",
    model: "text-embedding-3-small",
  },
  tools: {
    approval_mode: "request",
    browser_control: { enabled: true, preferred: "cdp-q-driver" },
  },
};

const sampleModels: ModelInfo[] = [
  {
    id: "openai/gpt-4.1",
    context_length: 128000,
    capabilities: {
      tool_calling: true,
      reasoning: { supported: true, control: "effort", supported_efforts: ["low", "medium", "high"] },
    },
  },
];

const sampleHealth: HealthStatus = {
  status: "ready",
  rdb: "ready",
  search: "ready",
  blob: "ready",
  gateway: { enabled: true, running: true, no_auth: true, urls: ["http://127.0.0.1:17072"] },
  mobile_web: {
    enabled: true,
    running: true,
    listen_ip: "127.0.0.1",
    port: 17071,
    bound_address: "127.0.0.1:17071",
    urls: ["http://127.0.0.1:17071/m"],
  },
};

const sampleUsage: UsageSummary = {
  totals: {
    calls: 4,
    prompt_tokens: 1000,
    completion_tokens: 250,
    cached_tokens: 400,
    cache_write_tokens: 50,
    total_tokens: 1250,
  },
  by_category: [
    {
      category: "chat",
      calls: 4,
      prompt_tokens: 1000,
      completion_tokens: 250,
      cached_tokens: 400,
      cache_write_tokens: 50,
      total_tokens: 1250,
    },
  ],
  by_model: [
    {
      model: "openai/gpt-4.1",
      calls: 4,
      prompt_tokens: 1000,
      completion_tokens: 250,
      cached_tokens: 400,
      cache_write_tokens: 50,
      total_tokens: 1250,
    },
  ],
  by_room: [],
};

describe("Phase 5 settingsHelpers", () => {
  it("parses ACP environment lines, strips prefixes, formats bytes, and generates unique IDs", () => {
    expect(parseACPEnvironment("FOO=bar\n#comment_without_equals\n BAZ = a=b ")).toEqual({
      FOO: "bar",
      BAZ: " a=b ",
    });
    expect(parseACPEnvironment("no_equals_here")).toBeUndefined();
    expect(stripProviderPrefix("openai/text-embedding-3-small", "openai")).toBe(
      "text-embedding-3-small",
    );
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(2048)).toBe("2.0 KiB");
    expect(formatBytes(2 * 1024 * 1024)).toBe("2.0 MiB");
    expect(uniqueId("openai", ["openai", "openai-2"])).toBe("openai-3");
  });

  it("cleans metadata, sampling, and behavior overrides cleanly", () => {
    expect(cleanMetadata({ context_length: 0, capabilities: {} })).toBeUndefined();
    expect(
      cleanMetadata({ context_length: 131072, capabilities: { tool_calling: true } }),
    ).toEqual({
      context_length: 131072,
      capabilities: { tool_calling: true },
    });
    expect(cleanSampling({ temperature: Number.NaN, top_p: 0.9 })).toEqual({ top_p: 0.9 });
    expect(cleanBehavior({ output_limit: 0 })).toBeUndefined();
    expect(findOwningProvider("openai/gpt-4.1", sampleCfg.llm.providers)).toEqual({
      providerIndex: 0,
      upstreamId: "gpt-4.1",
    });

    expect(
      getIncompleteConfigReason({
        ...sampleCfg,
        embeddings: { enabled: false },
        asr: { enabled: true },
      }),
    ).toBe("Select a Provider or enter a Base URL for ASR to auto-save.");
    expect(
      getIncompleteConfigReason({
        ...sampleCfg,
        embeddings: { enabled: false },
        asr: { enabled: true, base_url: "http://192.168.219.119/v1" },
      }),
    ).toBe("Select an ASR model to auto-save.");
    expect(
      getIncompleteConfigReason({
        ...sampleCfg,
        embeddings: { enabled: false },
        asr: { enabled: true, base_url: "http://192.168.219.119/v1", model: "Qwen/Qwen3-ASR-1.7B" },
      }),
    ).toBeNull();
    expect(
      getIncompleteConfigReason({
        ...sampleCfg,
        embeddings: { enabled: true, provider_id: "openai", model: "text-embedding-3-small" },
      }),
    ).toBe("Set Embeddings model and positive dimensions to auto-save.");
  });
});

describe("Phase 5 Settings Liquid Glass components", () => {
  const client = new QClient();

  it("renders SettingsWorkspace header shell and all 8 tab panels cleanly", () => {
    const workspaceHtml = renderToStaticMarkup(
      <SettingsWorkspace client={client} routeTab="providers" onSelectTab={() => {}} />,
    );
    expect(workspaceHtml).toContain("Settings &amp; Configuration");
    expect(workspaceHtml).toContain("System &amp; Storage Status");
    expect(workspaceHtml).toContain("Refresh Models");

    const rolesHtml = renderToStaticMarkup(
      <ModelsAndRolesTab
        cfg={sampleCfg}
        models={sampleModels}
        decisionModels={[]}
        onChange={() => {}}
      />,
    );
    expect(rolesHtml).toContain("Default Role Models");
    expect(rolesHtml).toContain("Discovered Models (1)");
    expect(rolesHtml).toContain("openai/gpt-4.1");

    const behaviorHtml = renderToStaticMarkup(
      <ModelBehaviorTab cfg={sampleCfg} models={sampleModels} onChange={() => {}} />,
    );
    expect(behaviorHtml).toContain("Model Behavior &amp; Metadata Overrides (1)");
    expect(behaviorHtml).toContain("Allow missing finish reason");

    const providersHtml = renderToStaticMarkup(
      <ProvidersTab cfg={sampleCfg} decisionModels={[]} onChange={() => {}} />,
    );
    expect(providersHtml).toContain("LLM Providers (1)");
    expect(providersHtml).toContain("Decisions Providers &amp; Models");

    const embeddingsHtml = renderToStaticMarkup(
      <EmbeddingsTab
        cfg={sampleCfg}
        models={sampleModels}
        onChange={() => {}}
        onReindex={async () => {}}
      />,
    );
    expect(embeddingsHtml).toContain("Vector Embeddings");
    expect(embeddingsHtml).toContain("Enable Vector Embeddings");

    const asrHtml = renderToStaticMarkup(
      <AsrTab cfg={sampleCfg} models={sampleModels} client={client} onChange={() => {}} />,
    );
    expect(asrHtml).toContain("Voice Commands &amp; Speech-to-Text (ASR)");
    expect(asrHtml).toContain("Enable Voice Commands &amp; ASR");
    expect(asrHtml).toContain("Auto-Stop &amp; Voice Activity Detection");
    expect(asrHtml).toContain("Silence Auto-Stop Delay (ms)");
    expect(asrHtml).toContain("Fetch Models");
    expect(asrHtml).toContain('role="combobox"');

    const toolsHtml = renderToStaticMarkup(<ToolsAndMcpTab cfg={sampleCfg} onChange={() => {}} />);
    expect(toolsHtml).toContain("Tools, Browser Control &amp; MCP");
    expect(toolsHtml).toContain("Browser Control Enabled");

    const storageHtml = renderToStaticMarkup(
      <StorageAndServerTab
        cfg={{
          ...sampleCfg,
          server: {
            ...sampleCfg.server,
            gateway: { enabled: true, listen_ip: "127.0.0.1", port: 17072, no_auth: true },
          },
        }}
        client={client}
        health={sampleHealth}
        onChange={() => {}}
      />,
    );
    expect(storageHtml).toContain("Mobile Web Server (Rooms Only)");
    expect(storageHtml).toContain("OpenAI-compatible Gateway");
    expect(storageHtml).toContain("Listening · No auth");
    expect(storageHtml).toContain("incur charges");
    expect(storageHtml).toContain("http://127.0.0.1:17072/v1");
    expect(storageHtml).toContain("http://127.0.0.1:17071/m");
    expect(storageHtml).toContain("Loom Garbage Collection");

    const usageHtml = renderToStaticMarkup(
      <UsageTab
        usage={sampleUsage}
        usageLoading={false}
        usageError=""
        onRefresh={async () => {}}
      />,
    );
    expect(usageHtml).toContain("Token Usage");
    expect(usageHtml).toContain("40.0% cache hit rate");
    expect(usageHtml).toContain("Cache Write Tokens");

    const rawHtml = renderToStaticMarkup(
      <RawJsonTab
        rawJson='{"version":2}'
        rawJsonDirty={true}
        onChangeRawJson={() => {}}
        onApplyRawJson={async () => {}}
      />,
    );
    expect(rawHtml).toContain("Raw config.json Editor");
    expect(rawHtml).toContain("Unsaved JSON edits");
    expect(rawHtml).toContain("Apply Raw JSON");
  });
});

describe("MCP credentials", () => {
  const server = {
    id: "tools", transport: "http", enabled: true, url: "https://example.com/mcp",
    auth: { type: "bearer", source: "keyring" },
  } as const;
  const cfg = { ...sampleCfg, embeddings: { ...sampleCfg.embeddings, enabled: false }, tools: { ...sampleCfg.tools, mcp_servers: [server] } };
  it("renders a separate credential editor and pauses autosave for incomplete authentication", () => {
    const html = renderToStaticMarkup(<ToolsAndMcpTab cfg={cfg} onChange={() => {}} />);
    expect(html).toContain('type="password"');
    expect(html).toContain("Save credentials");
    expect(getIncompleteConfigReason(cfg)).toBeNull();
    expect(getIncompleteConfigReason({ ...cfg, tools: { ...cfg.tools, mcp_servers: [{ ...server, url: "http://example.com" }] } })).toContain("HTTPS");
    expect(getIncompleteConfigReason({ ...cfg, tools: { ...cfg.tools, mcp_servers: [{ ...server, auth: { type: "headers", source: "keyring", header_names: ["Authorization"] } }] } })).toContain("non-reserved");
  });
  it("allows OAuth with only the MCP URL and validates manual overrides", () => {
    const oauth = { ...server, auth: { type: "oauth" as const } };
    const draft = { ...cfg, tools: { ...cfg.tools, mcp_servers: [oauth] } };
    expect(getIncompleteConfigReason(draft)).toBeNull();
    const html = renderToStaticMarkup(<ToolsAndMcpTab cfg={draft} onChange={() => {}} />);
    expect(html).toContain("Sign in");
    expect(html).toContain("OAuth settings (optional)");
    expect(getIncompleteConfigReason({ ...cfg, tools: { ...cfg.tools, mcp_servers: [{ ...oauth, auth: { type: "oauth", issuer: "http://invalid.example" } }] } })).toContain("HTTPS issuer");
  });
  it("sends values only to the credential action", async () => {
    const requests: {path: string; headers: Headers; body: string}[] = [];
    const client = new QClient({ fetchFn: async (path,init) => {
      requests.push({ path: String(path), headers: new Headers(init?.headers), body: String(init?.body) });
      return Response.json({ servers: [] });
    }});
    await client.mcpAction(server, "credentials", {token:"test-only"});
    await client.putConfig(cfg);
    expect(requests[0].path).toBe("/api/v1/mcp/servers/tools/credentials");
    expect(requests[0].headers.get("X-Q-MCP")).toBe("1");
    expect(JSON.parse(requests[0].body).values.token).toBe("test-only");
    expect(requests[1].body).not.toContain("test-only");
  });
});

it("shows ordered fallback candidates and holds auto-save until a distinct fallback is selected", () => {
  const draft = (model: string) => ({
    ...sampleCfg,
    embeddings: { ...sampleCfg.embeddings, enabled: false },
    llm: { ...sampleCfg.llm, model_groups: { heavy: { candidates: [
      { model: "openai/gpt-4.1", timeout: "45s" }, { model },
    ] } } },
  });
  expect(getIncompleteConfigReason(draft(""))).toContain("group:heavy");
  expect(getIncompleteConfigReason(draft("openai/gpt-4.1"))).toContain("distinct");
  const cfg = draft("other/model");
  expect(getIncompleteConfigReason(cfg)).toBeNull();
  const html = renderToStaticMarkup(<ModelsAndRolesTab cfg={cfg} models={sampleModels} decisionModels={[]} onChange={() => {}} />);
  expect(html).toContain("group:heavy");
  expect(html).toContain("45s");
  expect(html).toContain("Fallback 1");
});

it("offers the full searchable catalog except groups and models assigned to other rows", () => {
  const models = Array.from({ length: 610 }, (_, i) => ({ id: "provider/model-" + i }));
  const candidates = [{ model: models[0].id }, { model: models[609].id }];
  const cfg = { ...sampleCfg, llm: { ...sampleCfg.llm, model_groups: { heavy: { candidates } } } };
  const html = renderToStaticMarkup(
    <ModelGroups cfg={cfg} models={[...models, { id: "group:heavy" }]} onChange={() => {}} />,
  );
  expect(html.match(/placeholder="Search provider or model…"/g)).toHaveLength(2);
  expect(html.match(/>609<\/span>/g)).toHaveLength(2);
});
