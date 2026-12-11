import type { Ref } from "react";
import { ArrowLeft, Brain, PanelRight, SlidersHorizontal } from "lucide-react";
import type { RoomDetail, RoomMember } from "@/client/types";
import { GlassButton } from "@/components/liquid-glass";
import { formatCharacterName } from "@/lib/utils";

export function RoomHeader({
  detail,
  activeMembers,
  primaryMember,
  activeTurn,
  actorPhase,
  compacting,
  mobile = false,
  showInspector = false,
  panelToggleRef,
  onBackMobile,
  onOpenMobileInspector,
  onOpenSettings,
  onCompact,
  onToggleInspector,
}: {
  detail: RoomDetail;
  activeMembers: RoomMember[];
  primaryMember?: RoomMember;
  activeTurn: boolean;
  actorPhase: string;
  compacting: boolean;
  mobile?: boolean;
  showInspector?: boolean;
  panelToggleRef?: Ref<HTMLButtonElement>;
  onBackMobile?: () => void;
  onOpenMobileInspector?: () => void;
  onOpenSettings: () => void;
  onCompact: () => void;
  onToggleInspector?: () => void;
}) {
  const memberSummary =
    activeMembers.length > 0
      ? activeMembers.map((m) => formatCharacterName(m.character_snapshot)).join(", ")
      : formatCharacterName(primaryMember?.character_snapshot ?? { name: "—" });

  if (mobile) {
    return (
      <header className="flex shrink-0 items-center justify-between gap-2 border-b border-border/80 bg-card/75 px-2.5 pt-[calc(0.625rem+env(safe-area-inset-top))] pb-2.5 backdrop-blur-xs">
        <div className="flex min-w-0 flex-1 items-center gap-1.5">
          <GlassButton
            type="button"
            size="sm"
            className="h-9 w-9 shrink-0 px-0"
            aria-label="Back to rooms"
            onClick={onBackMobile}
          >
            <ArrowLeft className="h-4 w-4" aria-hidden="true" />
          </GlassButton>
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-1.5">
              <h2 className="truncate text-sm font-semibold">{detail.room.title}</h2>
              {(activeTurn || actorPhase) && (
                <span className="inline-flex shrink-0 items-center rounded-full bg-primary/15 px-2 py-0.5 text-[10px] font-medium text-primary animate-pulse">
                  {actorPhase || "thinking"}
                </span>
              )}
            </div>
            <div className="truncate text-[11px] text-muted-foreground">
              {memberSummary}
              {detail.room.work_dir ? ` · ${detail.room.work_dir}` : ""}
            </div>
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          <GlassButton
            type="button"
            size="sm"
            className="h-9 w-9 px-0"
            disabled={!primaryMember}
            onClick={onOpenMobileInspector}
            title="Actor State & Memory"
            aria-label="Actor State & Memory"
          >
            <Brain className="h-4 w-4" aria-hidden="true" />
          </GlassButton>
          <GlassButton
            type="button"
            size="sm"
            className="h-9 w-9 px-0"
            disabled={activeTurn}
            onClick={onOpenSettings}
            title={
              activeTurn
                ? "Finish or stop the active turn before editing room settings"
                : "Room settings"
            }
            aria-label="Room settings"
          >
            <SlidersHorizontal className="h-4 w-4" aria-hidden="true" />
          </GlassButton>
        </div>
      </header>
    );
  }

  return (
    <header className="flex flex-wrap items-center justify-between gap-2 border-b border-border/80 bg-card/65 px-5 py-3 backdrop-blur-xs">
      <div className="min-w-0">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="truncate text-base font-semibold">{detail.room.title}</h2>
          <span className="inline-flex items-center rounded-full bg-secondary px-2.5 py-0.5 text-xs font-medium text-secondary-foreground">
            {memberSummary}
          </span>
          {detail.room.work_dir && (
            <span
              className="inline-flex max-w-xs items-center truncate rounded-full border border-border bg-background/80 px-2.5 py-0.5 font-mono text-[11px] text-muted-foreground"
              title={detail.room.work_dir}
            >
              {detail.room.work_dir}
            </span>
          )}
          {(activeTurn || actorPhase) && (
            <span className="inline-flex items-center rounded-full bg-primary/15 px-2.5 py-0.5 text-xs font-medium text-primary animate-pulse">
              {actorPhase || "thinking"}
            </span>
          )}
        </div>
        <p className="mt-0.5 text-xs text-muted-foreground">
          Persona: {detail.room.persona_snapshot.name} · Mode: {detail.room.mode}
        </p>
      </div>
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <GlassButton
          type="button"
          size="sm"
          icon={<SlidersHorizontal aria-hidden="true" />}
          iconPosition="start"
          disabled={activeTurn}
          onClick={onOpenSettings}
          title={
            activeTurn
              ? "Finish or stop the active turn before editing room settings"
              : "Edit room settings"
          }
        >
          Room Settings
        </GlassButton>
        <GlassButton
          type="button"
          size="sm"
          disabled={activeTurn || compacting}
          onClick={onCompact}
        >
          {compacting ? "Compacting…" : "Compact"}
        </GlassButton>
        {onToggleInspector && (
          <GlassButton
            ref={panelToggleRef}
            type="button"
            size="sm"
            icon={<PanelRight aria-hidden="true" />}
            iconPosition="start"
            aria-expanded={showInspector}
            aria-controls={showInspector ? "room-side-panel" : undefined}
            title={showInspector ? "Hide room panel" : "Show State and File Changes"}
            onClick={onToggleInspector}
          >
            {showInspector ? "Hide Panel" : "Show State"}
          </GlassButton>
        )}
      </div>
    </header>
  );
}
