import type { ConfigView, VoiceSendMode } from "@/client/types";
import { Switch } from "@/components/liquid-glass/controls/Switch";
import { EMBEDDING_CAPABLE_PROVIDER_TYPES, parseIntOpt } from "../settingsHelpers";
import {
  INPUT_CLASS,
  LABEL_CLASS,
  SECTION_CARD_CLASS,
  SELECT_CLASS,
  TEXTAREA_CLASS,
} from "./settingsStyles";

export function AsrTab({
  cfg,
  onChange,
}: {
  cfg: ConfigView;
  onChange: (next: ConfigView) => void;
}) {
  const asr = cfg.asr ?? {
    enabled: false,
    timeout_ms: 240000,
    voice_send_mode: "auto" as VoiceSendMode,
  };

  const updateASR = (patch: Partial<NonNullable<ConfigView["asr"]>>) =>
    onChange({ ...cfg, asr: { ...asr, ...patch } });

  const compatibleProviders = (cfg.llm.providers ?? []).filter((p) =>
    EMBEDDING_CAPABLE_PROVIDER_TYPES.has(p.type),
  );
  const selectedProviderId = asr.provider_id ?? "";
  const selectedProvider = compatibleProviders.find((p) => p.id === selectedProviderId);
  const usingConfiguredProvider = selectedProviderId !== "";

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

      <div className="rounded-xl border border-border/70 bg-muted/20 px-4 py-3">
        <Switch
          size="md"
          label="Enable Voice Commands & ASR"
          checked={asr.enabled}
          onChange={(checked) => updateASR({ enabled: checked })}
        />
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        <div className="space-y-1.5">
          <label htmlFor="asr-voice-mode" className={LABEL_CLASS}>
            Composer Voice Behavior
          </label>
          <select
            id="asr-voice-mode"
            className={SELECT_CLASS}
            value={asr.voice_send_mode ?? "auto"}
            onChange={(e) => updateASR({ voice_send_mode: e.target.value as VoiceSendMode })}
          >
            <option value="auto">Voice Command (Auto-send immediately)</option>
            <option value="draft">Dictation (Insert text into message box)</option>
          </select>
          <p className="text-[11px] text-muted-foreground">
            Can also be toggled per recording directly in the room composer.
          </p>
        </div>

        <div className="space-y-1.5">
          <label htmlFor="asr-provider" className={LABEL_CLASS}>
            Provider
          </label>
          <select
            id="asr-provider"
            className={SELECT_CLASS}
            value={selectedProviderId}
            onChange={(e) => {
              const nextPid = e.target.value;
              if (nextPid) {
                updateASR({
                  provider_id: nextPid,
                  base_url: undefined,
                  api_key_env: undefined,
                });
              } else {
                updateASR({ provider_id: undefined });
              }
            }}
          >
            <option value="">Custom standalone endpoint (Base URL)</option>
            {compatibleProviders.map((p, idx) => (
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
          </select>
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

      <div className="grid gap-4 md:grid-cols-3">
        <div className="space-y-1.5">
          <label htmlFor="asr-model" className={LABEL_CLASS}>
            ASR Model
          </label>
          <input
            id="asr-model"
            className={INPUT_CLASS}
            value={asr.model ?? ""}
            onChange={(e) => updateASR({ model: e.target.value || undefined })}
            placeholder="Qwen/Qwen3-ASR-1.7B"
          />
        </div>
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
