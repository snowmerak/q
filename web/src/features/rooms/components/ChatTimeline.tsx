import { useEffect, useRef } from "react";
import { AlertTriangle, RotateCcw } from "lucide-react";
import type {
  MessageBubble,
  RoomDetail,
  ToolInvocation,
  UserQuestion,
} from "@/client/types";
import { CharacterAvatar } from "@/components/app/CharacterAvatar";
import { MarkdownContent } from "@/components/app/MarkdownContent";
import { GlassButton } from "@/components/liquid-glass";
import type { StreamingBubble, ThinkingStream } from "@/features/rooms/hooks/useRoomSession";
import type { MessageActivity } from "@/features/rooms/timelineActivity";
import {
  ApprovalRequestCard,
  TurnActivityDisclosure,
  UserQuestionCard,
} from "@/features/tools/ToolCards";
import { cn } from "@/lib/utils";

export function ChatTimeline({
  detail,
  messages,
  nextBeforeSeq,
  toolActivityByMessageId,
  liveInvocations,
  liveThinking,
  streaming,
  pendingApprovals,
  pendingQuestions,
  latestTurn,
  activeTurn,
  mobile = false,
  mediaUrl,
  onLoadOlder,
  onOpenArtifact,
  onResolveApproval,
  onAnswerQuestion,
  onRetryTurn,
}: {
  detail: RoomDetail;
  messages: MessageBubble[];
  nextBeforeSeq?: number;
  toolActivityByMessageId: Record<string, MessageActivity>;
  liveInvocations: ToolInvocation[];
  liveThinking: ThinkingStream | null;
  streaming: StreamingBubble | null;
  pendingApprovals: ToolInvocation[];
  pendingQuestions: UserQuestion[];
  latestTurn?: RoomDetail["turns"][number];
  activeTurn: boolean;
  mobile?: boolean;
  mediaUrl: (id: string) => string;
  onLoadOlder: () => void;
  onOpenArtifact: (artifactId: string) => void;
  onResolveApproval: (
    invocationId: string,
    decision: "approve" | "reject",
    reason: string,
  ) => Promise<void>;
  onAnswerQuestion: (questionId: string, answerText: string) => Promise<void>;
  onRetryTurn: (turnId: string) => void;
}) {
  const scrollContainerRef = useRef<HTMLDivElement | null>(null);
  const avatarByCharacterId = new Map(
    detail.members.map((m) => [m.character_id, m.character_snapshot.avatar_artifact_id]),
  );

  const liveActivityActorId = liveThinking?.actorId ?? liveInvocations[0]?.actor_id;
  const liveActivityActorName =
    liveThinking?.actorName ??
    detail.members.find((m) => m.character_id === liveActivityActorId)?.character_snapshot.name ??
    "Character";

  const failedTurn =
    !activeTurn && latestTurn && (latestTurn.status === "failed" || latestTurn.status === "cancelled")
      ? latestTurn
      : null;

  useEffect(() => {
    const container = scrollContainerRef.current;
    if (!container) return;
    container.scrollTo({ top: container.scrollHeight, behavior: "smooth" });
  }, [
    messages.length,
    streaming?.content,
    liveThinking?.content,
    liveInvocations.length,
    pendingApprovals.length,
    pendingQuestions.length,
  ]);

  return (
    <div
      ref={scrollContainerRef}
      className={cn(
        "min-h-0 flex-1 overflow-y-auto overscroll-contain",
        mobile ? "px-3 py-3" : "px-5 py-4",
      )}
    >
      <div className="mx-auto flex w-full max-w-3xl flex-col gap-3">
        {nextBeforeSeq && (
          <div className="flex justify-center pb-2">
            <GlassButton type="button" size="sm" onClick={onLoadOlder}>
              Load earlier messages
            </GlassButton>
          </div>
        )}

        {messages.map((msg) => {
          if (msg.role === "system") {
            return (
              <div key={msg.id} className="my-1 flex w-full justify-center px-4">
                <p className="max-w-[85%] whitespace-pre-wrap break-words text-center text-xs italic leading-relaxed text-muted-foreground/85">
                  {msg.content}
                </p>
              </div>
            );
          }

          const isUser = msg.role === "user";
          const msgActivity = toolActivityByMessageId[msg.id];
          return (
            <div
              key={msg.id}
              className={cn(
                "flex w-full",
                mobile ? "gap-2" : "gap-2.5",
                isUser ? "justify-end" : "justify-start",
              )}
            >
              {!isUser && (
                <CharacterAvatar
                  name={msg.author_name}
                  avatarArtifactId={avatarByCharacterId.get(msg.author_id)}
                  mediaUrl={mediaUrl}
                  size={mobile ? "sm" : "md"}
                  className="mt-1"
                />
              )}
              <div
                className={cn(
                  "flex min-w-0 flex-col gap-1.5",
                  mobile ? "max-w-[84%]" : "max-w-[78%]",
                  isUser ? "items-end" : "items-start",
                )}
              >
                {!isUser &&
                  msgActivity &&
                  (msgActivity.thinking || msgActivity.invocations.length > 0) && (
                    <TurnActivityDisclosure
                      thinking={msgActivity.thinking}
                      invocations={msgActivity.invocations}
                      onOpenArtifact={onOpenArtifact}
                    />
                  )}
                <div
                  className={cn(
                    "w-full rounded-2xl px-3.5 py-2.5 text-sm shadow-xs sm:px-4",
                    isUser
                      ? "rounded-br-sm bg-primary text-primary-foreground"
                      : "rounded-bl-sm border border-border bg-card text-card-foreground",
                  )}
                >
                  <div
                    className={cn(
                      "mb-1 flex items-center gap-2 text-[11px]",
                      isUser ? "text-primary-foreground/80" : "text-muted-foreground",
                    )}
                  >
                    <span className="font-medium">{msg.author_name}</span>
                    <span>
                      {new Date(msg.created_at).toLocaleTimeString([], {
                        hour: "2-digit",
                        minute: "2-digit",
                      })}
                    </span>
                  </div>
                  <MarkdownContent content={msg.content} tone={isUser ? "inverted" : "default"} />
                </div>
              </div>
              {isUser && (
                <CharacterAvatar
                  name={msg.author_name}
                  avatarArtifactId={detail.room.persona_snapshot.avatar_artifact_id}
                  mediaUrl={mediaUrl}
                  fallbackIcon="user"
                  size={mobile ? "sm" : "md"}
                  className="mt-1"
                />
              )}
            </div>
          );
        })}

        {(Boolean(liveThinking?.content.trim()) || liveInvocations.length > 0) && (
          <div className="flex w-full justify-start gap-2.5">
            <CharacterAvatar
              name={liveActivityActorName}
              avatarArtifactId={
                liveActivityActorId ? avatarByCharacterId.get(liveActivityActorId) : undefined
              }
              mediaUrl={mediaUrl}
              size={mobile ? "sm" : "md"}
              className="mt-1"
            />
            <div className={cn("min-w-0 flex-1", mobile ? "max-w-[84%]" : "max-w-[78%]")}>
              <TurnActivityDisclosure
                thinking={liveThinking?.content}
                invocations={liveInvocations}
                isLive={activeTurn}
                onOpenArtifact={onOpenArtifact}
              />
            </div>
          </div>
        )}

        {pendingApprovals.map((inv) => {
          const isStale = Boolean(latestTurn && inv.turn_id !== latestTurn.id);
          return (
            <ApprovalRequestCard
              key={inv.id}
              invocation={inv}
              stale={isStale}
              onResolve={onResolveApproval}
            />
          );
        })}

        {pendingQuestions.map((q) => {
          const isStale = Boolean(latestTurn && q.turn_id !== latestTurn.id);
          return (
            <UserQuestionCard
              key={q.id}
              question={q}
              stale={isStale}
              onAnswer={onAnswerQuestion}
            />
          );
        })}

        {streaming && (
          <div className="flex w-full justify-start gap-2.5">
            <CharacterAvatar
              name={streaming.actorName}
              avatarArtifactId={avatarByCharacterId.get(streaming.actorId)}
              mediaUrl={mediaUrl}
              size={mobile ? "sm" : "md"}
              className="mt-1"
            />
            <div
              className={cn(
                "min-w-0 rounded-2xl rounded-bl-sm border border-primary/40 bg-card px-3.5 py-2.5 text-sm shadow-xs sm:px-4",
                mobile ? "max-w-[84%]" : "max-w-[78%]",
              )}
            >
              <div className="mb-1 flex items-center gap-2 text-[11px] text-muted-foreground">
                <span className="font-medium">{streaming.actorName}</span>
                <span>streaming…</span>
              </div>
              <MarkdownContent content={streaming.content} tone="default" />
            </div>
          </div>
        )}

        {failedTurn && (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-destructive/40 bg-destructive/8 px-4 py-2.5 text-xs">
            <div className="flex min-w-0 items-center gap-2">
              <AlertTriangle className="h-4 w-4 shrink-0 text-destructive" aria-hidden="true" />
              <span className="break-words">
                Turn {failedTurn.status}: {failedTurn.error_message || failedTurn.error_code}
              </span>
            </div>
            <GlassButton
              type="button"
              size="sm"
              icon={<RotateCcw aria-hidden="true" />}
              iconPosition="start"
              onClick={() => onRetryTurn(failedTurn.id)}
            >
              Retry
            </GlassButton>
          </div>
        )}
      </div>
    </div>
  );
}
