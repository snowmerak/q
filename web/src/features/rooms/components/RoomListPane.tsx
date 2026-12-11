import { useMemo, useState } from "react";
import { Bot, ChevronRight, MessageSquarePlus, Search, Trash2 } from "lucide-react";
import type { RoomSummary } from "@/client/types";
import { CharacterAvatar } from "@/components/app/CharacterAvatar";
import { GLASS_PRIMARY_CLASS } from "@/components/app/glassStyles";
import { ThemeSwitcher } from "@/components/app/ThemeSwitcher";
import { GlassButton } from "@/components/liquid-glass";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import { cn, formatCharacterName } from "@/lib/utils";

function summarizeRoom(item: RoomSummary) {
  const active = item.members.filter((m) => m.active);
  const primary = (active[0] ?? item.members[0])?.character_snapshot;
  const charName =
    active.length > 0
      ? active.map((m) => formatCharacterName(m.character_snapshot)).join(", ")
      : formatCharacterName(primary ?? { name: "No character" });
  return { primary, charName };
}

export function RoomListPane({
  rooms,
  selectedRoomId,
  mobile = false,
  healthy = null,
  errorMsg = "",
  mediaUrl,
  onSelectRoom,
  onCreateClick,
  onDeleteRequest,
  onDismissError,
}: {
  rooms: RoomSummary[];
  selectedRoomId: string;
  mobile?: boolean;
  healthy?: boolean | null;
  errorMsg?: string;
  mediaUrl: (artifactId: string) => string;
  onSelectRoom: (roomId: string) => void;
  onCreateClick: () => void;
  onDeleteRequest: (room: RoomSummary) => void;
  onDismissError?: () => void;
}) {
  const [filterText, setFilterText] = useState("");

  const filteredRooms = useMemo(() => {
    const q = filterText.trim().toLowerCase();
    if (!q) return rooms;
    return rooms.filter((item) => {
      const { charName } = summarizeRoom(item);
      return (
        item.room.title.toLowerCase().includes(q) ||
        charName.toLowerCase().includes(q) ||
        item.room.persona_snapshot.name.toLowerCase().includes(q) ||
        (item.room.work_dir?.toLowerCase().includes(q) ?? false)
      );
    });
  }, [rooms, filterText]);

  if (mobile) {
    return (
      <div className="flex h-full min-h-0 flex-1 flex-col overflow-hidden">
        <header className="flex shrink-0 items-center justify-between gap-2 border-b border-border/80 bg-card/80 px-4 pt-[calc(0.75rem+env(safe-area-inset-top))] pb-3 backdrop-blur-xs">
          <div className="flex min-w-0 items-center gap-2.5">
            <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-primary text-sm font-bold text-primary-foreground shadow-xs">
              Q
            </div>
            <span className="truncate text-base font-semibold tracking-tight">Rooms</span>
            <span
              title={healthy === null ? "Checking…" : healthy ? "System Ready" : "System Degraded"}
              className={cn(
                "h-2 w-2 shrink-0 rounded-full",
                healthy === null
                  ? "bg-muted-foreground"
                  : healthy
                    ? "bg-emerald-500"
                    : "bg-amber-500",
              )}
            />
          </div>
          <div className="flex shrink-0 items-center gap-2">
            <ThemeSwitcher className="h-8 w-8" />
            <GlassButton
              type="button"
              size="sm"
              material="tinted"
              icon={<MessageSquarePlus aria-hidden="true" />}
              iconPosition="start"
              onClick={onCreateClick}
              className={GLASS_PRIMARY_CLASS}
            >
              New
            </GlassButton>
          </div>
        </header>

        {errorMsg && (
          <div className="mx-3 mt-3 flex items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3.5 py-2 text-xs text-destructive">
            <span className="min-w-0 break-words">{errorMsg}</span>
            {onDismissError && (
              <button type="button" className="shrink-0 underline cursor-pointer" onClick={onDismissError}>
                Dismiss
              </button>
            )}
          </div>
        )}

        {rooms.length > 4 && (
          <div className="px-3 pt-3">
            <GlassInput
              size="sm"
              start={<Search className="h-3.5 w-3.5" aria-hidden="true" />}
              value={filterText}
              onValueChange={setFilterText}
              placeholder="Filter rooms…"
              aria-label="Filter rooms"
              className="w-full"
            />
          </div>
        )}

        <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-3">
          {rooms.length === 0 ? (
            <div className="flex h-full min-h-[280px] flex-col items-center justify-center gap-3 px-4 text-center">
              <Bot className="h-10 w-10 text-muted-foreground/60" aria-hidden="true" />
              <div className="text-base font-medium">No rooms yet</div>
              <p className="max-w-xs text-xs text-muted-foreground">
                Create a room to chat with your configured characters on mobile.
              </p>
              <GlassButton
                type="button"
                size="sm"
                material="tinted"
                icon={<MessageSquarePlus aria-hidden="true" />}
                iconPosition="start"
                onClick={onCreateClick}
                className={GLASS_PRIMARY_CLASS}
              >
                Create Room
              </GlassButton>
            </div>
          ) : filteredRooms.length === 0 ? (
            <div className="py-12 text-center text-xs text-muted-foreground">
              No rooms match “{filterText.trim()}”.
            </div>
          ) : (
            <div className="space-y-2 pb-4">
              {filteredRooms.map((item) => {
                const { primary, charName } = summarizeRoom(item);
                return (
                  <div
                    key={item.room.id}
                    role="button"
                    tabIndex={0}
                    onClick={() => onSelectRoom(item.room.id)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" || e.key === " ") {
                        e.preventDefault();
                        onSelectRoom(item.room.id);
                      }
                    }}
                    className="flex cursor-pointer items-center justify-between gap-2 rounded-xl border border-border bg-card px-3.5 py-3 text-left shadow-xs transition-colors active:bg-accent/70"
                  >
                    <CharacterAvatar
                      name={primary?.name ?? "Character"}
                      avatarArtifactId={primary?.avatar_artifact_id}
                      mediaUrl={mediaUrl}
                      size="sm"
                    />
                    <div className="min-w-0 flex-1 space-y-1">
                      <div className="flex items-center gap-2">
                        <span className="truncate text-sm font-semibold">{item.room.title}</span>
                        <span className="inline-flex shrink-0 items-center rounded-full border border-border px-2 py-0.5 text-[10px] font-medium text-muted-foreground">
                          {item.room.mode}
                        </span>
                      </div>
                      <div className="truncate text-xs text-muted-foreground">
                        {charName} · {item.room.persona_snapshot.name}
                      </div>
                      {item.room.work_dir && (
                        <div
                          className="truncate font-mono text-[11px] text-muted-foreground/80"
                          title={item.room.work_dir}
                        >
                          {item.room.work_dir}
                        </div>
                      )}
                    </div>
                    <div className="flex shrink-0 items-center gap-1">
                      <button
                        type="button"
                        title="Delete room"
                        aria-label={`Delete ${item.room.title}`}
                        className="cursor-pointer rounded-md p-2 text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                        onClick={(e) => {
                          e.stopPropagation();
                          onDeleteRequest(item);
                        }}
                      >
                        <Trash2 className="h-4 w-4" aria-hidden="true" />
                      </button>
                      <ChevronRight className="h-4 w-4 text-muted-foreground/70" aria-hidden="true" />
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </div>
    );
  }

  return (
    <aside className="flex w-72 shrink-0 flex-col border-r border-border/80 bg-card/70 backdrop-blur-xs">
      <div className="flex items-center justify-between border-b border-border/80 px-4 py-3">
        <span className="text-sm font-semibold tracking-tight">Rooms</span>
        <GlassButton
          type="button"
          size="sm"
          material="tinted"
          icon={<MessageSquarePlus aria-hidden="true" />}
          iconPosition="start"
          onClick={onCreateClick}
          className={GLASS_PRIMARY_CLASS}
        >
          New
        </GlassButton>
      </div>

      {rooms.length > 4 && (
        <div className="border-b border-border/60 px-2.5 py-2">
          <GlassInput
            size="sm"
            start={<Search className="h-3.5 w-3.5" aria-hidden="true" />}
            value={filterText}
            onValueChange={setFilterText}
            placeholder="Filter rooms…"
            aria-label="Filter rooms"
            className="w-full"
          />
        </div>
      )}

      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-2">
        {rooms.length === 0 ? (
          <div className="px-3 py-8 text-center text-xs text-muted-foreground">
            No rooms yet. Create a character &amp; persona first, then start a room.
          </div>
        ) : filteredRooms.length === 0 ? (
          <div className="px-3 py-8 text-center text-xs text-muted-foreground">
            No rooms match “{filterText.trim()}”.
          </div>
        ) : (
          <div className="space-y-1">
            {filteredRooms.map((item) => {
              const selected = item.room.id === selectedRoomId;
              const { primary, charName } = summarizeRoom(item);
              return (
                <div
                  key={item.room.id}
                  role="button"
                  tabIndex={0}
                  onClick={() => onSelectRoom(item.room.id)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" || e.key === " ") {
                      e.preventDefault();
                      onSelectRoom(item.room.id);
                    }
                  }}
                  className={cn(
                    "group flex cursor-pointer items-center justify-between gap-2 rounded-xl px-3 py-2.5 text-sm transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring",
                    selected
                      ? "bg-primary/12 text-foreground font-medium ring-1 ring-primary/25"
                      : "text-muted-foreground hover:bg-accent/70 hover:text-foreground",
                  )}
                >
                  <CharacterAvatar
                    name={primary?.name ?? "Character"}
                    avatarArtifactId={primary?.avatar_artifact_id}
                    mediaUrl={mediaUrl}
                    size="sm"
                  />
                  <div className="min-w-0 flex-1">
                    <div className="truncate">{item.room.title}</div>
                    <div className="truncate text-xs text-muted-foreground">
                      {charName} · {item.room.persona_snapshot.name}
                    </div>
                  </div>
                  <button
                    type="button"
                    title="Delete room"
                    aria-label={`Delete ${item.room.title}`}
                    className="cursor-pointer rounded p-1 text-muted-foreground opacity-0 transition-opacity hover:bg-destructive/10 hover:text-destructive focus:opacity-100 group-hover:opacity-100"
                    onClick={(e) => {
                      e.stopPropagation();
                      onDeleteRequest(item);
                    }}
                  >
                    <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                  </button>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </aside>
  );
}
