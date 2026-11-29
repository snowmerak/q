import type { RoomDetail, RoomMember, RoomMemoriesResponse } from "@/client/types";
import { Badge } from "@/components/ui/badge";
import { Card } from "@/components/ui/card";
import { CharacterAvatar } from "@/components/ui/character-avatar";
import { Separator } from "@/components/ui/separator";
import { cn } from "@/lib/utils";

export function RoomInspectorBody({
  detail,
  primaryMember,
  memories,
  onSelectMember,
  mediaUrl,
}: {
  detail: RoomDetail;
  primaryMember: RoomMember;
  memories: RoomMemoriesResponse | null;
  onSelectMember: (characterId: string) => void;
  mediaUrl?: (artifactId: string) => string;
}) {
  const filteredMemories = (memories?.memories ?? []).filter(
    (m) =>
      m.kind !== "value_history" &&
      (detail.members.length <= 1 || m.owner_id === primaryMember.character_id),
  );

  return (
    <div className="space-y-5 text-xs">
      {detail.members.length > 1 ? (
        <div className="flex flex-wrap gap-1 rounded-md border border-border bg-muted/30 p-2">
          {detail.members.map((m) => {
            const selected = m.character_id === primaryMember.character_id;
            return (
              <button
                key={m.character_id}
                type="button"
                onClick={() => onSelectMember(m.character_id)}
                className={cn(
                  "flex items-center gap-1.5 rounded-md px-2 py-1 text-xs font-medium transition-colors cursor-pointer",
                  selected
                    ? "bg-primary text-primary-foreground"
                    : "bg-background text-muted-foreground hover:text-foreground border border-border",
                )}
              >
                <CharacterAvatar
                  name={m.character_snapshot.name}
                  avatarArtifactId={m.character_snapshot.avatar_artifact_id}
                  mediaUrl={mediaUrl}
                  size="xs"
                />
                {m.character_snapshot.name}
                {!m.active && " (off)"}
              </button>
            );
          })}
        </div>
      ) : (
        <div className="flex items-center gap-2 font-semibold text-foreground">
          <CharacterAvatar
            name={primaryMember.character_snapshot.name}
            avatarArtifactId={primaryMember.character_snapshot.avatar_artifact_id}
            mediaUrl={mediaUrl}
            size="xs"
          />
          {primaryMember.character_snapshot.name}
        </div>
      )}

      <section className="space-y-2">
        <div className="font-semibold text-foreground">Affect &amp; Relationship</div>
        <Card className="p-3 space-y-1.5 bg-background">
          <div className="flex justify-between">
            <span className="text-muted-foreground">Self Valence</span>
            <span className="font-mono">{primaryMember.actor_state.self.valence}</span>
          </div>
          <div className="flex justify-between">
            <span className="text-muted-foreground">Self Activation</span>
            <span className="font-mono">{primaryMember.actor_state.self.activation}</span>
          </div>
          <div className="flex justify-between">
            <span className="text-muted-foreground">Stressed</span>
            <span>{primaryMember.actor_state.self.stressed ? "Yes" : "No"}</span>
          </div>
          {primaryMember.actor_state.relationships?.[detail.room.persona_id] && (
            <>
              <Separator className="my-1.5" />
              <div className="flex justify-between">
                <span className="text-muted-foreground">User Trust</span>
                <span className="font-mono">
                  {primaryMember.actor_state.relationships[detail.room.persona_id].trust}
                </span>
              </div>
              <div className="flex justify-between">
                <span className="text-muted-foreground">User Valence</span>
                <span className="font-mono">
                  {primaryMember.actor_state.relationships[detail.room.persona_id].valence}
                </span>
              </div>
            </>
          )}
        </Card>
      </section>

      <section className="space-y-2">
        <div className="flex items-center justify-between font-semibold">
          <span>Values</span>
          <Badge variant="outline">rev {primaryMember.actor_state.values_revision}</Badge>
        </div>
        {(primaryMember.actor_state.values ?? []).length === 0 ? (
          <p className="text-muted-foreground">No consolidated values recorded yet.</p>
        ) : (
          <ul className="space-y-1.5">
            {(primaryMember.actor_state.values ?? []).map((v) => (
              <li key={v.id} className="rounded-md border border-border bg-background p-2">
                {v.text}
              </li>
            ))}
          </ul>
        )}
      </section>

      {primaryMember.actor_state.compressed_memo && (
        <section className="space-y-2">
          <div className="font-semibold">Compressed Memo</div>
          <div className="rounded-md border border-border bg-background p-2.5 leading-relaxed text-muted-foreground">
            {primaryMember.actor_state.compressed_memo}
          </div>
        </section>
      )}

      <section className="space-y-2">
        <div className="font-semibold">Memories ({filteredMemories.length})</div>
        <div className="space-y-1.5">
          {filteredMemories.map((m) => (
            <div
              key={m.id}
              className="rounded-md border border-border bg-background p-2 space-y-1"
            >
              <div className="text-[10px] text-muted-foreground">
                {m.kind} · {new Date(m.occurred_at).toLocaleString()}
              </div>
              <div className="break-words">{m.content}</div>
            </div>
          ))}
        </div>
      </section>
    </div>
  );
}
