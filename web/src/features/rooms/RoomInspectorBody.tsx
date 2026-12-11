import type { RoomDetail, RoomMember, RoomMemoriesResponse, UsageSummary } from "@/client/types";
import { CharacterAvatar } from "@/components/app/CharacterAvatar";
import { cn, formatCharacterName } from "@/lib/utils";

export function RoomInspectorBody({
  detail,
  primaryMember,
  memories,
  onSelectMember,
  mediaUrl,
  roomUsage,
  onCompact,
  compacting,
  activeTurn,
}: {
  detail: RoomDetail;
  primaryMember: RoomMember;
  memories: RoomMemoriesResponse | null;
  onSelectMember: (characterId: string) => void;
  mediaUrl?: (artifactId: string) => string;
  roomUsage?: UsageSummary | null;
  onCompact?: () => void;
  compacting?: boolean;
  activeTurn?: boolean;
}) {
  const filteredMemories = (memories?.memories ?? []).filter(
    (m) =>
      m.kind !== "value_history" &&
      (detail.members.length <= 1 || m.owner_id === primaryMember.character_id),
  );
  const goals = primaryMember.actor_state.goals ?? [];
  const goalGroups = [
    { title: "Long-term", goals: goals.filter((goal) => goal.horizon === "long") },
    { title: "Medium-term", goals: goals.filter((goal) => goal.horizon === "medium") },
  ];

  return (
    <div className="space-y-5 text-xs">
      {detail.members.length > 1 ? (
        <div className="flex flex-wrap gap-1 rounded-lg border border-border bg-muted/35 p-2">
          {detail.members.map((m) => {
            const selected = m.character_id === primaryMember.character_id;
            return (
              <button
                key={m.character_id}
                type="button"
                onClick={() => onSelectMember(m.character_id)}
                className={cn(
                  "flex cursor-pointer items-center gap-1.5 rounded-md px-2 py-1 text-xs font-medium transition-colors",
                  selected
                    ? "bg-primary text-primary-foreground"
                    : "border border-border bg-background text-muted-foreground hover:text-foreground",
                )}
              >
                <CharacterAvatar
                  name={m.character_snapshot.name}
                  avatarArtifactId={m.character_snapshot.avatar_artifact_id}
                  mediaUrl={mediaUrl}
                  size="xs"
                />
                {formatCharacterName(m.character_snapshot)}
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
          {formatCharacterName(primaryMember.character_snapshot)}
        </div>
      )}

      <section className="space-y-2">
        <div className="font-semibold text-foreground">Affect &amp; Relationship</div>
        <div className="space-y-1.5 rounded-xl border border-border bg-background p-3 shadow-xs">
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
              <hr className="my-1.5 border-border" />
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
        </div>
      </section>

      <section className="space-y-2">
        <div className="flex items-center justify-between font-semibold">
          <span>Values</span>
          <span className="inline-flex items-center rounded-full border border-border px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
            rev {primaryMember.actor_state.values_revision}
          </span>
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

      <section className="space-y-2">
        <div className="flex items-center justify-between font-semibold">
          <span>Goals</span>
          <span className="inline-flex items-center rounded-full border border-border px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
            rev {primaryMember.actor_state.goals_revision ?? 0}
          </span>
        </div>
        {goals.length === 0 ? (
          <p className="text-muted-foreground">No active goals recorded yet.</p>
        ) : (
          goalGroups.map(({ title, goals: groupGoals }) =>
            groupGoals.length > 0 && (
              <div key={title} className="space-y-1.5">
                <h3 className="font-medium text-muted-foreground">{title}</h3>
                <ul className="space-y-1.5">
                  {groupGoals.map((goal) => (
                    <li
                      key={goal.id}
                      className="flex items-start justify-between gap-2 rounded-md border border-border bg-background p-2"
                    >
                      <span
                        className={cn(
                          "min-w-0 break-words",
                          goal.status === "cleared" && "text-muted-foreground line-through",
                        )}
                      >
                        {goal.text}
                      </span>
                      {goal.status === "cleared" && (
                        <span className="inline-flex shrink-0 items-center rounded-full border border-border px-2 py-0.5 text-[10px] font-medium text-muted-foreground">
                          cleared
                        </span>
                      )}
                    </li>
                  ))}
                </ul>
              </div>
            ),
          )
        )}
      </section>

      {(roomUsage || onCompact) && (
        <section className="space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="font-semibold">Token Usage &amp; Context</h3>
            {onCompact && (
              <button
                type="button"
                disabled={activeTurn || compacting}
                onClick={onCompact}
                className="inline-flex h-8 cursor-pointer items-center justify-center rounded-md border border-border bg-background px-3 text-xs font-medium transition-colors hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50"
              >
                {compacting ? "Compacting…" : "Compact Context"}
              </button>
            )}
          </div>
          {roomUsage && <RoomUsageBreakdown usage={roomUsage} />}
        </section>
      )}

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
              className="space-y-1 rounded-md border border-border bg-background p-2"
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

function RoomUsageBreakdown({ usage }: { usage: UsageSummary }) {
  const totals = usage.totals;
  const cacheRate =
    totals.prompt_tokens > 0
      ? ` (${((totals.cached_tokens / totals.prompt_tokens) * 100).toFixed(1)}% hit rate)`
      : "";
  const stats = [
    { label: "Calls", value: totals.calls.toLocaleString() },
    { label: "Input", value: totals.prompt_tokens.toLocaleString() },
    { label: "Output", value: totals.completion_tokens.toLocaleString() },
    { label: "Total", value: totals.total_tokens.toLocaleString() },
    { label: "Cached", value: totals.cached_tokens.toLocaleString() + cacheRate },
  ];
  const breakdowns = [
    {
      title: "By Category",
      rows: usage.by_category.map((row) => ({ label: row.category, tokens: row.total_tokens })),
    },
    {
      title: "By Model",
      rows: usage.by_model.map((row) => ({ label: row.model, tokens: row.total_tokens })),
    },
  ];

  return (
    <div className="space-y-2 rounded-xl border border-border bg-background p-3 shadow-xs">
      <dl className="space-y-1">
        {stats.map(({ label, value }) => (
          <div key={label} className="flex justify-between gap-2">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="text-right font-mono">{value}</dd>
          </div>
        ))}
      </dl>
      {totals.calls === 0 && <p className="text-muted-foreground">No token usage recorded yet.</p>}
      {breakdowns.map(({ title, rows }) =>
        rows.length > 0 && (
          <div key={title} className="space-y-1 border-t border-border pt-2">
            <h4 className="font-medium">{title}</h4>
            <dl className="space-y-1">
              {rows.map(({ label, tokens }) => (
                <div key={label} className="flex justify-between gap-2">
                  <dt className="min-w-0 break-words text-muted-foreground">{label}</dt>
                  <dd className="shrink-0 font-mono">{tokens.toLocaleString()} tokens</dd>
                </div>
              ))}
            </dl>
          </div>
        ),
      )}
    </div>
  );
}
