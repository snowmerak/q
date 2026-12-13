import { useEffect, useRef, useState, type ChangeEvent, type KeyboardEvent } from "react";
import { Loader2, Mic, Send, Square, Upload, Zap } from "lucide-react";
import type { QClient } from "@/client/api";
import type { ASRVADMode, VoiceSendMode } from "@/client/types";
import { GLASS_DANGER_CLASS, GLASS_PRIMARY_CLASS } from "@/components/app/glassStyles";
import { GlassButton } from "@/components/liquid-glass";
import { toast } from "@/components/liquid-glass/glass-toast";
import { useVoiceRecorder } from "@/features/rooms/hooks/useVoiceRecorder";
import { cn } from "@/lib/utils";

const LEVEL_BAR_WEIGHTS = [0.22, 0.38, 0.54, 0.7, 0.86] as const;

function formatElapsed(sec: number): string {
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
}

export function ChatComposer({
  client,
  activeTurn,
  busySubmit,
  mobile = false,
  asrEnabled = false,
  defaultVoiceSendMode = "draft",
  vadMode = "rms",
  silenceMs = 1500,
  onSendOrCutIn,
  onStop,
}: {
  client?: QClient;
  activeTurn: boolean;
  busySubmit: boolean;
  mobile?: boolean;
  asrEnabled?: boolean;
  defaultVoiceSendMode?: VoiceSendMode;
  vadMode?: ASRVADMode;
  silenceMs?: number;
  onSendOrCutIn: (text: string) => Promise<boolean>;
  onStop: () => void;
}) {
  const [composerText, setComposerText] = useState("");
  const [voiceModeOverride, setVoiceModeOverride] = useState<VoiceSendMode | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const handleTranscriptRef = useRef<(transcript: string | null) => Promise<void>>(async () => {});

  const voiceSendMode: VoiceSendMode = voiceModeOverride ?? defaultVoiceSendMode;
  const showVoice = Boolean(asrEnabled && client);

  const voice = useVoiceRecorder(client, {
    vadMode,
    silenceMs,
    continuous: voiceSendMode === "draft",
    onAutoTranscript: (text) => handleTranscriptRef.current(text),
    onNotice: (msg) => toast(msg),
  });

  const submit = async () => {
    const trimmed = composerText.trim();
    if (!trimmed || busySubmit) return;
    const ok = await onSendOrCutIn(trimmed);
    if (ok) {
      setComposerText("");
    }
  };

  const handleTranscript = async (transcript: string | null) => {
    if (transcript === null) return;
    const clean = transcript.trim();
    if (!clean) {
      toast("No speech detected.");
      return;
    }
    const existing = composerText.trim();
    const combined = existing ? `${existing}\n${clean}` : clean;

    if (voiceSendMode === "auto" && !busySubmit) {
      const ok = await onSendOrCutIn(combined);
      if (ok) {
        setComposerText("");
        toast.success(activeTurn ? "Voice cut-in sent" : "Voice command sent");
        return;
      }
      setComposerText(combined);
      return;
    }

    setComposerText((prev) => (prev.trim() ? `${prev.trimEnd()} ${clean}` : clean));
    window.setTimeout(() => {
      textareaRef.current?.focus();
    }, 0);
  };

  useEffect(() => {
    handleTranscriptRef.current = handleTranscript;
  });

  const handleMicPress = async () => {
    if (voice.phase === "transcribing" || busySubmit) return;
    if (voice.phase === "recording") {
      const text = await voice.stopAndTranscribe();
      if (text !== null) {
        await handleTranscript(text);
      }
      return;
    }
    if (!voice.canRecordMic) {
      fileInputRef.current?.click();
      return;
    }
    await voice.startRecording();
  };

  const handleFileChange = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = "";
    if (!file) return;
    const text = await voice.transcribeAudioFile(file);
    await handleTranscript(text);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing) return;
    if (e.key === "Enter" && !e.shiftKey) {
      const isCoarse =
        typeof window !== "undefined" && window.matchMedia?.("(pointer: coarse)").matches;
      if (isCoarse) return;
      e.preventDefault();
      void submit();
    }
  };

  return (
    <div
      className={cn(
        "shrink-0 border-t border-border/80 bg-card/65 backdrop-blur-xs",
        mobile
          ? "px-3 pt-2.5 pb-[calc(0.625rem+env(safe-area-inset-bottom))]"
          : "px-5 py-3",
      )}
    >
      <div className="mx-auto max-w-3xl space-y-2">
        {showVoice && (
          <input
            ref={fileInputRef}
            type="file"
            accept="audio/*"
            capture="user"
            hidden
            onChange={(e) => void handleFileChange(e)}
          />
        )}

        {showVoice && voice.phase === "recording" && (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-2xl border border-red-500/35 bg-red-500/10 px-3 py-2 text-xs">
            <div className="flex flex-wrap items-center gap-2">
              <span className="h-2.5 w-2.5 rounded-full bg-red-500 animate-pulse" aria-hidden="true" />
              <span className="font-medium text-foreground">
                Recording{" "}
                <span className="font-mono tabular-nums">{formatElapsed(voice.elapsedSec)}</span>
              </span>
              <span className="flex h-4 items-end gap-0.5" aria-hidden="true">
                {LEVEL_BAR_WEIGHTS.map((w, idx) => (
                  <span
                    key={idx}
                    className={cn(
                      "w-1 rounded-full transition-colors",
                      voice.audioLevel >= w ? "bg-red-500" : "bg-red-500/25",
                    )}
                    style={{ height: `${35 + idx * 14}%` }}
                  />
                ))}
              </span>
              <span className="rounded-full border border-border/70 bg-background/70 px-2 py-0.5 text-[11px] text-muted-foreground">
                {voice.vadLoading
                  ? "Loading Silero VAD…"
                  : voice.activeVadMode === "off"
                    ? "Manual stop"
                    : voice.silenceProgress > 0.25
                      ? voiceSendMode === "draft"
                        ? "Cutting utterance…"
                        : "Auto-stopping…"
                      : voice.speechDetected
                        ? voice.activeVadMode === "silero"
                          ? "Speaking (Silero)"
                          : "Speaking"
                        : voice.activeVadMode === "silero"
                          ? "Listening (Silero)"
                          : "Listening…"}
              </span>
              {voice.transcribingCount > 0 && (
                <span className="inline-flex items-center gap-1 rounded-full border border-border/70 bg-background/70 px-2 py-0.5 text-[11px] text-primary">
                  <Loader2 className="h-3 w-3 animate-spin" aria-hidden="true" />
                  Transcribing…
                </span>
              )}
              <button
                type="button"
                onClick={() =>
                  setVoiceModeOverride(voiceSendMode === "auto" ? "draft" : "auto")
                }
                className="cursor-pointer rounded-full border border-border/80 bg-background/80 px-2 py-0.5 text-[11px] font-medium text-muted-foreground hover:text-foreground"
                title="Switch between immediate voice command and draft dictation"
              >
                Mode: {voiceSendMode === "auto" ? "Auto-send" : "Draft"}
              </button>
            </div>
            <div className="flex items-center gap-1.5">
              <GlassButton type="button" size="sm" onClick={voice.cancelRecording}>
                Cancel
              </GlassButton>
              <GlassButton
                type="button"
                size="sm"
                material="tinted"
                onClick={() => void handleMicPress()}
                className={GLASS_PRIMARY_CLASS}
              >
                {voiceSendMode === "auto"
                  ? activeTurn
                    ? "Stop & Cut-in"
                    : "Stop & Send"
                  : "Stop"}
              </GlassButton>
            </div>
          </div>
        )}

        {showVoice && voice.phase === "transcribing" && (
          <div
            role="status"
            className="flex items-center gap-2 rounded-2xl border border-border/80 bg-card/85 px-3 py-2 text-xs text-muted-foreground"
          >
            <Loader2 className="h-3.5 w-3.5 animate-spin text-primary" aria-hidden="true" />
            <span>Transcribing voice audio…</span>
          </div>
        )}

        {showVoice && voice.error && (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-destructive/40 bg-destructive/10 px-3 py-1.5 text-xs text-destructive">
            <span className="min-w-0 break-words">{voice.error}</span>
            <div className="flex shrink-0 items-center gap-2">
              <button
                type="button"
                className="inline-flex cursor-pointer items-center gap-1 font-medium underline"
                onClick={() => {
                  voice.clearError();
                  fileInputRef.current?.click();
                }}
              >
                <Upload className="h-3 w-3" aria-hidden="true" />
                Upload audio
              </button>
              <button
                type="button"
                className="cursor-pointer underline"
                onClick={voice.clearError}
              >
                Dismiss
              </button>
            </div>
          </div>
        )}

        <div className="flex items-end gap-2">
          {showVoice && voice.phase === "idle" && (
            <GlassButton
              type="button"
              size={mobile ? "md" : "sm"}
              className={cn(mobile ? "h-11 w-11 px-0" : "h-9 w-9 px-0", "shrink-0")}
              aria-label={voice.canRecordMic ? "Start voice command" : "Upload voice audio"}
              title={
                voice.canRecordMic
                  ? `Voice command (${voiceSendMode === "auto" ? "auto-send" : "draft"})`
                  : "Upload or record audio file (live mic requires HTTPS or localhost)"
              }
              disabled={busySubmit}
              onClick={() => void handleMicPress()}
            >
              <Mic className="h-4 w-4" aria-hidden="true" />
            </GlassButton>
          )}

          <textarea
            ref={textareaRef}
            value={composerText}
            onChange={(e) => setComposerText(e.target.value)}
            onKeyDown={onKeyDown}
            aria-label={activeTurn ? "Cut in message" : "Message input"}
            placeholder={
              activeTurn
                ? "Type to cut in mid-turn, or press Stop to cancel…"
                : mobile
                  ? "Write a message…"
                  : "Write a message to chat… (Enter to send, Shift+Enter for newline)"
            }
            className={cn(
              "flex w-full min-w-0 flex-1 rounded-xl border border-input bg-background px-3 py-2 text-sm shadow-xs outline-none placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50",
              mobile ? "min-h-[44px] max-h-36 resize-none text-base" : "min-h-[52px] max-h-40 resize-y",
            )}
          />
          {activeTurn ? (
            <div className="flex shrink-0 flex-col gap-1.5">
              <GlassButton
                type="button"
                size="sm"
                material="tinted"
                icon={<Zap aria-hidden="true" />}
                iconPosition="start"
                disabled={!composerText.trim() || busySubmit}
                onClick={() => void submit()}
                className={GLASS_PRIMARY_CLASS}
              >
                Cut-in
              </GlassButton>
              <GlassButton
                type="button"
                size="sm"
                material="tinted"
                icon={<Square aria-hidden="true" />}
                iconPosition="start"
                onClick={onStop}
                title="Stop the active turn"
                className={GLASS_DANGER_CLASS}
              >
                Stop
              </GlassButton>
            </div>
          ) : (
            <GlassButton
              type="button"
              material="tinted"
              icon={<Send aria-hidden="true" />}
              iconPosition="start"
              className={`shrink-0 ${GLASS_PRIMARY_CLASS}`}
              disabled={!composerText.trim() || busySubmit}
              onClick={() => void submit()}
            >
              Send
            </GlassButton>
          )}
        </div>
      </div>
    </div>
  );
}
