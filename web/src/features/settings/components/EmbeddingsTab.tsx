import { Database } from "lucide-react";
import type { ConfigView, ModelInfo } from "@/client/types";
import { ModelSelect } from "@/components/app/ModelSelect";
import { GlassActionButton } from "@/components/liquid-glass";
import { Switch } from "@/components/liquid-glass/controls/Switch";
import {
  EMBEDDING_CAPABLE_PROVIDER_TYPES,
  parseIntOpt,
  stripProviderPrefix,
} from "../settingsHelpers";
import { INPUT_CLASS, LABEL_CLASS, SECTION_CARD_CLASS, SELECT_CLASS } from "./settingsStyles";

export function EmbeddingsTab({
  cfg,
  models,
  onChange,
  onReindex,
}: {
  cfg: ConfigView;
  models: ModelInfo[];
  onChange: (next: ConfigView) => void;
  onReindex: () => Promise<void>;
}) {
  const emb = cfg.embeddings;
  const updateEmb = (patch: Partial<ConfigView["embeddings"]>) =>
    onChange({ ...cfg, embeddings: { ...emb, ...patch } });

  const embeddingProviders = (cfg.llm.providers ?? []).filter((p) =>
    EMBEDDING_CAPABLE_PROVIDER_TYPES.has(p.type),
  );
  const selectedProviderId = emb.provider_id ?? "";
  const selectedProvider = embeddingProviders.find((p) => p.id === selectedProviderId);
  const usingConfiguredProvider = selectedProviderId !== "";

  const providerPrefix = selectedProvider?.prefix?.trim() ?? "";
  const providerModels = usingConfiguredProvider
    ? models
        .filter((m) => (providerPrefix ? m.id.startsWith(`${providerPrefix}/`) : true))
        .map((m) => {
          const stripped = stripProviderPrefix(m.id, providerPrefix);
          return {
            id: stripped,
            label: stripped !== m.id ? `${stripped} (${m.id})` : m.id,
          };
        })
    : [];

  return (
    <section className={SECTION_CARD_CLASS}>
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h2 className="text-base font-semibold text-foreground">Vector Embeddings</h2>
          <p className="mt-0.5 text-xs text-muted-foreground">
            Reuse a configured OpenAI-compatible LLM provider or point to a standalone{" "}
            <code>/embeddings</code> endpoint for hybrid vector recall and knowledge search.
          </p>
        </div>
        <GlassActionButton
          type="button"
          size="sm"
          icon={<Database aria-hidden="true" />}
          pendingLabel="Starting…"
          successLabel="Reindex started"
          errorLabel="Reindex failed"
          resetAfter={1800}
          onAction={onReindex}
        >
          Reindex Search
        </GlassActionButton>
      </div>

      <div className="rounded-xl border border-border/70 bg-muted/20 px-4 py-3">
        <Switch
          size="md"
          label="Enable Vector Embeddings"
          checked={emb.enabled}
          onChange={(checked) => updateEmb({ enabled: checked })}
        />
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        <div className="space-y-1.5">
          <label htmlFor="emb-provider" className={LABEL_CLASS}>
            Provider
          </label>
          <select
            id="emb-provider"
            className={SELECT_CLASS}
            value={selectedProviderId}
            onChange={(e) => {
              const nextPid = e.target.value;
              if (nextPid) {
                updateEmb({
                  provider_id: nextPid,
                  base_url: undefined,
                  api_key_env: undefined,
                });
              } else {
                updateEmb({ provider_id: undefined });
              }
            }}
          >
            {embeddingProviders.map((p, idx) => (
              <option key={idx} value={p.id}>
                {p.id} ({p.type}
                {p.enabled ? "" : " — disabled"})
              </option>
            ))}
            {usingConfiguredProvider && !selectedProvider && (
              <option value={selectedProviderId}>
                {selectedProviderId} (not in Providers)
              </option>
            )}
            <option value="">Custom standalone endpoint (Base URL)</option>
          </select>
          {usingConfiguredProvider && (
            <p className="text-xs text-muted-foreground">
              Base URL, API key, and custom headers are inherited from the selected LLM provider.
            </p>
          )}
        </div>

        <div className="space-y-1.5">
          <label htmlFor="emb-model" className={LABEL_CLASS}>
            Embedding Model
          </label>
          {usingConfiguredProvider ? (
            <ModelSelect
              id="emb-model"
              value={emb.model ?? ""}
              options={providerModels}
              emptyLabel="— Select embedding model —"
              customPlaceholder="text-embedding-3-small"
              onChange={(v) => updateEmb({ model: v || undefined })}
            />
          ) : (
            <input
              id="emb-model"
              className={INPUT_CLASS}
              value={emb.model ?? ""}
              onChange={(e) => updateEmb({ model: e.target.value || undefined })}
              placeholder="text-embedding-3-small"
            />
          )}
        </div>
      </div>

      {!usingConfiguredProvider && (
        <div className="grid gap-4 md:grid-cols-2">
          <div className="space-y-1.5">
            <label htmlFor="emb-url" className={LABEL_CLASS}>
              Base URL
            </label>
            <input
              id="emb-url"
              className={INPUT_CLASS}
              value={emb.base_url ?? ""}
              onChange={(e) => updateEmb({ base_url: e.target.value || undefined })}
              placeholder="https://api.openai.com/v1"
            />
          </div>
          <div className="space-y-1.5">
            <label htmlFor="emb-key-env" className={LABEL_CLASS}>
              API Key Env Var
            </label>
            <input
              id="emb-key-env"
              className={INPUT_CLASS}
              value={emb.api_key_env ?? ""}
              onChange={(e) => updateEmb({ api_key_env: e.target.value || undefined })}
              placeholder="OPENAI_API_KEY"
            />
          </div>
        </div>
      )}

      <div className="grid gap-4 md:grid-cols-2">
        <div className="space-y-1.5">
          <label htmlFor="emb-rev" className={LABEL_CLASS}>
            Revision Tag
          </label>
          <input
            id="emb-rev"
            className={INPUT_CLASS}
            value={emb.revision ?? ""}
            onChange={(e) => updateEmb({ revision: e.target.value || undefined })}
            placeholder="v1"
          />
        </div>
        <div className="space-y-1.5">
          <label htmlFor="emb-dim" className={LABEL_CLASS}>
            Dimensions
          </label>
          <input
            id="emb-dim"
            type="number"
            min={0}
            className={INPUT_CLASS}
            value={emb.dimensions ?? ""}
            onChange={(e) => updateEmb({ dimensions: parseIntOpt(e.target.value) })}
            placeholder="1536 (0 for provider default)"
          />
        </div>
        <div className="space-y-1.5">
          <label htmlFor="emb-timeout" className={LABEL_CLASS}>
            Timeout (ms)
          </label>
          <input
            id="emb-timeout"
            type="number"
            min={0}
            className={INPUT_CLASS}
            value={emb.timeout_ms ?? ""}
            onChange={(e) => updateEmb({ timeout_ms: parseIntOpt(e.target.value) })}
            placeholder="15000"
          />
        </div>
        <div className="space-y-1.5">
          <label htmlFor="emb-q-prefix" className={LABEL_CLASS}>
            Query Prefix
          </label>
          <input
            id="emb-q-prefix"
            className={INPUT_CLASS}
            value={emb.query_prefix ?? ""}
            onChange={(e) => updateEmb({ query_prefix: e.target.value || undefined })}
            placeholder="Optional, e.g. 'query: '"
          />
        </div>
        <div className="space-y-1.5">
          <label htmlFor="emb-d-prefix" className={LABEL_CLASS}>
            Document Prefix
          </label>
          <input
            id="emb-d-prefix"
            className={INPUT_CLASS}
            value={emb.document_prefix ?? ""}
            onChange={(e) => updateEmb({ document_prefix: e.target.value || undefined })}
            placeholder="Optional, e.g. 'passage: '"
          />
        </div>
      </div>
    </section>
  );
}
