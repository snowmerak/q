import { useState, type KeyboardEvent } from "react";
import { Send, Square, Zap } from "lucide-react";
import { GLASS_DANGER_CLASS, GLASS_PRIMARY_CLASS } from "@/components/app/glassStyles";
import { GlassButton } from "@/components/liquid-glass";
import { cn } from "@/lib/utils";

export function ChatComposer({
  activeTurn,
  busySubmit,
  mobile = false,
  onSendOrCutIn,
  onStop,
}: {
  activeTurn: boolean;
  busySubmit: boolean;
  mobile?: boolean;
  onSendOrCutIn: (text: string) => Promise<boolean>;
  onStop: () => void;
}) {
  const [composerText, setComposerText] = useState("");

  const submit = async () => {
    const trimmed = composerText.trim();
    if (!trimmed || busySubmit) return;
    const ok = await onSendOrCutIn(trimmed);
    if (ok) {
      setComposerText("");
    }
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
      <div className="mx-auto flex max-w-3xl items-end gap-2">
        <textarea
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
  );
}
