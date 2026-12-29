import { useEffect, useRef, useState } from "react";
import { RefreshCw } from "lucide-react";
import type { QClient } from "@/client/api";
import type { ASRModelOption, ASRVADMode, ConfigView, ModelInfo, VoiceSendMode } from "@/client/types";
import { ModelSelect, type ModelSelectOption } from "@/components/app/ModelSelect";
import { GlassButton } from "@/components/liquid-glass";
import { Switch } from "@/components/liquid-glass/controls/Switch";
import { GlassSelect } from "@/components/liquid-glass/glass-select";
import {
  EMBEDDING_CAPABLE_PROVIDER_TYPES,
  parseIntOpt,
  stripProviderPrefix,
} from "../settingsHelpers";
import { INPUT_CLASS, LABEL_CLASS, SECTION_CARD_CLASS, TEXTAREA_CLASS } from "./settingsStyles";

const CUSTOM_PROVIDER_SENTINEL = "__q_custom_asr_endpoint__";

export function AsrTab({
  cfg,
  models = [],
  client,
  onChange,
}: {
  cfg: ConfigView;
  models?: ModelInfo[];
  client?: QClient;
  onChange: (next: ConfigView) => void;
}) {
  const asr = cfg.asr ?? {
    enabled: false,
    timeout_ms: 240000,
    voice_send_mode: "draft" as VoiceSendMode,
    vad_mode: "rms" as ASRVADMode,
    silence_ms: 1500,
  };
  const vadMode: ASRVADMode = asr.vad_mode ?? "rms";

  const updateASR = (patch: Partial<NonNullable<ConfigView["asr"]>>) =>
    onChange({ ...cfg, asr: { ...asr, ...patch } });

  const compatibleProviders = (cfg.llm.providers ?? []).filter((p) =>
    EMBEDDING_CAPABLE_PROVIDER_TYPES.has(p.type),
  );
  const selectedProviderId = asr.provider_id ?? "";
  const selectedProvider = compatibleProviders.find((p) => p.id === selectedProviderId);
  const usingConfiguredProvider = selectedProviderId !== "";

  const [fetchedModels, setFetchedModels] = useState<ASRModelOption[]>([]);
  const [fetchingModels, setFetchingModels] = useState(false);
  const [fetchError, setFetchError] = useState("");
  const fetchSeqRef = useRef(0);

  const fetchModels = async (target: {
    providerId: string;
    baseUrl: string;
    apiKeyEnv: string;
  }) => {
    if (!client) return;
    if (!target.providerId && !target.baseUrl.trim()) return;

    const seq = ++fetchSeqRef.current;
    setFetchingModels(true);
    setFetchError("");
    try {
      const res = await client.listASRModels(
        target.providerId
          ? { provider_id: target.providerId }
          : {
              base_url: target.baseUrl.trim(),
              api_key_env: target.apiKeyEnv.trim() || undefined,
            },
      );
      if (fetchSeqRef.current !== seq) return;
      setFetchedModels(res.models ?? []);
    } catch (err) {
      if (fetchSeqRef.current !== seq) return;
      setFetchError(err instanceof Error ? err.message : "Failed to fetch ASR models");
    } finally {
      if (fetchSeqRef.current === seq) {
        setFetchingModels(false);
      }
    }
  };

  const providerPrefix = selectedProvider?.prefix?.trim() ?? "";
  const cachedProviderModels: ModelSelectOption[] = usingConfiguredProvider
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

  const cachedProviderCount = cachedProviderModels.length;
  const baseUrlValue = asr.base_url ?? "";
  const apiKeyEnvValue = asr.api_key_env ?? "";

  useEffect(() => {
    if (!client) return;
    let active = true;
    if (usingConfiguredProvider) {
      if (cachedProviderCount > 0) return;
      const timer = setTimeout(() => {
        if (!active) return;
        const seq = ++fetchSeqRef.current;
        setFetchingModels(true);
        setFetchError("");
        void client
          .listASRModels({ provider_id: selectedProviderId })
          .then((res) => {
            if (!active || fetchSeqRef.current !== seq) return;
            setFetchedModels(res.models ?? []);
          })
          .catch((err) => {
            if (!active || fetchSeqRef.current !== seq) return;
            setFetchError(err instanceof Error ? err.message : "Failed to fetch ASR models");
          })
          .finally(() => {
            if (active && fetchSeqRef.current === seq) {
              setFetchingModels(false);
            }
          });
      }, 250);
      return () => {
        active = false;
        clearTimeout(timer);
      };
    }

    const trimmedUrl = baseUrlValue.trim();
    if (!/^https?:\/\//i.test(trimmedUrl)) return;
    const timer = setTimeout(() => {
      if (!active) return;
      const seq = ++fetchSeqRef.current;
      setFetchingModels(true);
      setFetchError("");
      void client
        .listASRModels({
          base_url: trimmedUrl,
          api_key_env: apiKeyEnvValue.trim() || undefined,
        })
        .then((res) => {
          if (!active || fetchSeqRef.current !== seq) return;
          setFetchedModels(res.models ?? []);
        })
        .catch((err) => {
          if (!active || fetchSeqRef.current !== seq) return;
          setFetchError(err instanceof Error ? err.message : "Failed to fetch ASR models");
        })
        .finally(() => {
          if (active && fetchSeqRef.current === seq) {
            setFetchingModels(false);
          }
        });
    }, 450);
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [
    apiKeyEnvValue,
    baseUrlValue,
    cachedProviderCount,
    client,
    selectedProviderId,
    usingConfiguredProvider,
  ]);

  const modelOptions: ModelSelectOption[] = [];
  const seenModelIds = new Set<string>();
  const addModelOption = (opt: ModelSelectOption) => {
    if (!opt.id || seenModelIds.has(opt.id)) return;
    seenModelIds.add(opt.id);
    modelOptions.push(opt);
  };
  for (const opt of cachedProviderModels) addModelOption(opt);
  for (const m of fetchedModels) {
    addModelOption({
      id: m.id,
      label: m.owned_by ? `${m.id} (${m.owned_by})` : m.id,
    });
  }

  const providerSelectOptions = [
    { value: CUSTOM_PROVIDER_SENTINEL, label: "Custom standalone endpoint (Base URL)" },
    ...compatibleProviders.map((p) => ({
      value: p.id,
      label: `${p.id} (${p.type}${p.enabled ? "" : " — disabled"})`,
    })),
    ...(usingConfiguredProvider && !selectedProvider
      ? [{ value: selectedProviderId, label: `${selectedProviderId} (not in Providers)` }]
      : []),
  ];

  const canFetch = Boolean(
    client && (usingConfiguredProvider || /^https?:\/\//i.test((asr.base_url ?? "").trim())),
  );

  return (
    <section className={SECTION_CARD_CLASS}>
      <div>
        <h2 className="text-base font-semibold text-foreground">
          Voice Commands &amp; Speech-to-Text (ASR)
        </h2>
        <p className="mt-0.5 text-xs text-muted-foreground">
          Connect any OpenAI-compatible <code>/v1/audio/transcriptions</code> server (e.g. Qwen3-ASR, Whisper, vLLM, or OpenAI) for desktop/mobile voice commands and the <code>transcribe_audio</code> agent tool.
        </p>
      </div>

      <div className="rounded-xl border border-border/70 bg-muted/20 px-4 py-3 space-y-1.5">
        <Switch
          size="md"
          label="Enable Voice Commands & ASR"
          checked={asr.enabled}
          onChange={(checked) => updateASR({ enabled: checked })}
        />
        {asr.enabled && (!(selectedProviderId || (asr.base_url ?? "").trim()) || !(asr.model ?? "").trim()) && (
          <p className="text-xs text-muted-foreground">
            Select a Provider/Base URL and ASR Model below — changes auto-save once complete.
          </p>
        )}
      </div>

      <div className="grid items-start gap-4 md:grid-cols-2">
        <div className="min-w-0 space-y-1.5">
          <GlassSelect
            label="Composer Voice Behavior"
            value={asr.voice_send_mode ?? "draft"}
            options={[
              { value: "draft", label: "Continuous Dictation — Insert until Stop (Default)" },
              { value: "auto", label: "Single Utterance — Auto-Send Immediately" },
            ]}
            onValueChange={(next) => {
              if (next) updateASR({ voice_send_mode: next as VoiceSendMode });
            }}
            className="w-full"
          />
          <p className="text-[11px] text-muted-foreground">
            Can also be toggled per recording directly in the room composer.
          </p>
        </div>

        <div className="min-w-0 space-y-1.5">
          <GlassSelect
            label="Provider"
            value={selectedProviderId || CUSTOM_PROVIDER_SENTINEL}
            options={providerSelectOptions}
            onValueChange={(next) => {
              if (!next) return;
              fetchSeqRef.current += 1;
              setFetchedModels([]);
              setFetchError("");
              if (next === CUSTOM_PROVIDER_SENTINEL) {
                updateASR({ provider_id: undefined });
              } else {
                updateASR({
                  provider_id: next,
                  base_url: undefined,
                  api_key_env: undefined,
                });
              }
            }}
            className="w-full"
          />
          {usingConfiguredProvider && (
            <p className="text-xs text-muted-foreground">
              Base URL, API key, and custom headers are inherited from the selected LLM provider.
            </p>
          )}
        </div>
      </div>

      {!usingConfiguredProvider && (
        <div className="grid gap-4 md:grid-cols-2">
          <div className="space-y-1.5">
            <label htmlFor="asr-base-url" className={LABEL_CLASS}>
              Base URL
            </label>
            <input
              id="asr-base-url"
              className={INPUT_CLASS}
              value={asr.base_url ?? ""}
              onChange={(e) => updateASR({ base_url: e.target.value || undefined })}
              placeholder="http://192.168.219.119/v1"
            />
            <p className="text-[11px] text-muted-foreground">
              Appends <code>/audio/transcriptions</code> automatically unless already present.
            </p>
          </div>
          <div className="space-y-1.5">
            <label htmlFor="asr-api-key-env" className={LABEL_CLASS}>
              API Key Env Var (optional)
            </label>
            <input
              id="asr-api-key-env"
              className={INPUT_CLASS}
              value={asr.api_key_env ?? ""}
              onChange={(e) => updateASR({ api_key_env: e.target.value || undefined })}
              placeholder="TIINY_API_KEY"
            />
          </div>
        </div>
      )}

      <div className="space-y-1.5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <label htmlFor="asr-model" className={LABEL_CLASS}>ASR Model</label>
          <GlassButton
            type="button"
            size="sm"
            icon={<RefreshCw className={fetchingModels ? "animate-spin" : ""} aria-hidden="true" />}
            iconPosition="start"
            disabled={!canFetch || fetchingModels}
            onClick={() =>
              void fetchModels({
                providerId: selectedProviderId,
                baseUrl: baseUrlValue,
                apiKeyEnv: apiKeyEnvValue,
              })
            }
          >
            {fetchingModels ? "Fetching…" : "Fetch Models"}
          </GlassButton>
        </div>
        <ModelSelect
          id="asr-model"
          value={asr.model ?? ""}
          options={modelOptions}
          emptyLabel="— Select ASR model —"
          customPlaceholder="Qwen/Qwen3-ASR-1.7B"
          onChange={(v) => updateASR({ model: v || undefined })}
        />
        {fetchError ? (
          <p className="text-[11px] text-destructive">{fetchError}</p>
        ) : fetchingModels ? (
          <p className="text-[11px] text-muted-foreground">Discovering models from /v1/models…</p>
        ) : modelOptions.length > 0 ? (
          <p className="text-[11px] text-muted-foreground">
            {modelOptions.length} model{modelOptions.length === 1 ? "" : "s"} discovered — or select Custom model ID…
          </p>
        ) : (
          <p className="text-[11px] text-muted-foreground">
            Select a provider or enter a Base URL to discover models automatically, or pick Custom model ID…
          </p>
        )}
      </div>

      <div className="rounded-xl border border-border/70 bg-muted/20 px-4 py-3 space-y-3">
        <div>
          <h3 className="text-sm font-medium text-foreground">
            Auto-Stop &amp; Voice Activity Detection
          </h3>
          <p className="mt-0.5 text-[11px] text-muted-foreground">
            Detects pauses to segment continuous dictation into the message box (Draft) or auto-send after one utterance (Auto-Send).
          </p>
        </div>

        <div className="grid items-start gap-4 md:grid-cols-2">
          <div className="min-w-0 space-y-1.5">
            <GlassSelect
              label="End-of-Speech Detection"
              value={vadMode}
              options={[
                { value: "rms", label: "Adaptive Silence Detection (Default)" },
                { value: "silero", label: "Silero VAD — Neural ONNX (Advanced)" },
                { value: "off", label: "Manual Stop Only (Off)" },
              ]}
              onValueChange={(next) => {
                if (next) updateASR({ vad_mode: next as ASRVADMode });
              }}
              className="w-full"
            />
            {vadMode === "silero" ? (
              <p className="text-[11px] text-muted-foreground">
                Uses local Silero neural ONNX/WASM (~17 MB loaded lazily on first mic tap) for better speech vs. background noise separation.
              </p>
            ) : vadMode === "rms" ? (
              <p className="text-[11px] text-muted-foreground">
                Lightweight Web Audio energy detector with automatic room noise calibration. Zero extra bundle download.
              </p>
            ) : (
              <p className="text-[11px] text-muted-foreground">
                Recording stays active until you tap Stop manually.
              </p>
            )}
          </div>

          {vadMode !== "off" && (
            <div className="space-y-1.5">
              <label htmlFor="asr-silence-ms" className={LABEL_CLASS}>
                Silence Auto-Stop Delay (ms)
              </label>
              <input
                id="asr-silence-ms"
                type="number"
                min={300}
                max={15000}
                step={100}
                className={INPUT_CLASS}
                value={asr.silence_ms ?? ""}
                onChange={(e) => updateASR({ silence_ms: parseIntOpt(e.target.value) })}
                placeholder="1500"
              />
              <p className="text-[11px] text-muted-foreground">
                Pause duration after speaking before auto-stopping (300–15000 ms, default 1500).
              </p>
            </div>
          )}
        </div>
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        <div className="space-y-1.5">
          <label htmlFor="asr-language" className={LABEL_CLASS}>
            Default Language (optional)
          </label>
          <input
            id="asr-language"
            className={INPUT_CLASS}
            value={asr.language ?? ""}
            onChange={(e) => updateASR({ language: e.target.value || undefined })}
            placeholder="Auto-detect (or ko, en)"
          />
        </div>
        <div className="space-y-1.5">
          <label htmlFor="asr-timeout" className={LABEL_CLASS}>
            Timeout (ms)
          </label>
          <input
            id="asr-timeout"
            type="number"
            min={1000}
            className={INPUT_CLASS}
            value={asr.timeout_ms ?? ""}
            onChange={(e) => updateASR({ timeout_ms: parseIntOpt(e.target.value) })}
            placeholder="240000"
          />
        </div>
      </div>

      <div className="space-y-1.5">
        <label htmlFor="asr-prompt" className={LABEL_CLASS}>
          Vocabulary / Context Prompt (optional)
        </label>
        <textarea
          id="asr-prompt"
          className={`${TEXTAREA_CLASS} min-h-[72px]`}
          value={asr.prompt ?? ""}
          onChange={(e) => updateASR({ prompt: e.target.value || undefined })}
          placeholder="Optional domain terms, project names, or formatting hints passed to the ASR model"
        />
      </div>

      <div className="rounded-xl border border-border/70 bg-muted/20 px-3.5 py-2.5 text-xs text-muted-foreground space-y-1">
        <div>
          <strong className="text-foreground">Mobile tip:</strong> Browser live microphone capture requires HTTPS or <code>localhost</code> (e.g. Tailscale HTTPS). Over plain LAN HTTP, tapping the microphone button lets you record or upload via the phone&apos;s native audio picker.
        </div>
      </div>
    </section>
  );
}
