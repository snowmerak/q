import { useEffect, useState } from "react";
import {
  Check,
  ChevronDown,
  ChevronRight,
  FileText,
  HelpCircle,
  ShieldAlert,
  Wrench,
  X,
} from "lucide-react";
import type { QClient } from "@/client/api";
import type { ArtifactReadResponse, ToolInvocation, UserQuestion } from "@/client/types";
import { GLASS_DANGER_CLASS, GLASS_PRIMARY_CLASS } from "@/components/app/glassStyles";
import { GlassButton } from "@/components/liquid-glass";
import {
  GlassDialog,
  GlassDialogContent,
  GlassDialogDescription,
  GlassDialogTitle,
} from "@/components/liquid-glass/glass-dialog";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import { cn } from "@/lib/utils";

export function TurnActivityDisclosure({
  thinking,
  invocations,
  isLive = false,
  onOpenArtifact,
}: {
  thinking?: string;
  invocations: ToolInvocation[];
  isLive?: boolean;
  onOpenArtifact: (artifactId: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const trimmedThinking = thinking?.trim() ?? "";
  if (!trimmedThinking && invocations.length === 0) {
    return null;
  }

  const runningTool = invocations.find((i) => i.status === "running");
  const failedCount = invocations.filter(
    (i) => i.status === "failed" || i.status === "rejected",
  ).length;

  return (
    <div className="w-full rounded-xl border border-border/75 bg-card/85 text-xs shadow-xs">
      <button
        type="button"
        onClick={() => setOpen((prev) => !prev)}
        className="flex w-full cursor-pointer items-center justify-between gap-2 px-3 py-1.5 text-left text-muted-foreground transition-colors hover:text-foreground"
        aria-expanded={open}
      >
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          {open ? (
            <ChevronDown className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          ) : (
            <ChevronRight className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          )}
          {trimmedThinking && (
            <span className="inline-flex items-center gap-1 font-medium text-foreground/85">
              Thinking
            </span>
          )}
          {invocations.length > 0 && (
            <span className="inline-flex items-center gap-1 font-medium text-foreground/85">
              <Wrench className="h-3 w-3 text-primary/80" aria-hidden="true" />
              {invocations.length} tool {invocations.length === 1 ? "call" : "calls"}
            </span>
          )}
          {runningTool ? (
            <span className="inline-flex items-center rounded-full bg-primary/15 px-2 py-0.5 font-mono text-[10px] font-medium text-primary animate-pulse">
              Running {runningTool.tool_name}
            </span>
          ) : (
            isLive &&
            trimmedThinking && (
              <span className="inline-flex items-center rounded-full bg-secondary px-2 py-0.5 text-[10px] font-medium text-secondary-foreground animate-pulse">
                thinking…
              </span>
            )
          )}
          {failedCount > 0 && (
            <span className="inline-flex items-center rounded-full bg-destructive/15 px-2 py-0.5 text-[10px] font-medium text-destructive">
              {failedCount} failed
            </span>
          )}
        </div>
        <span className="shrink-0 text-[11px] text-muted-foreground/80">
          {open ? "Hide" : "Details"}
        </span>
      </button>

      {open && (
        <div className="space-y-2 border-t border-border/60 px-3 py-2.5">
          {trimmedThinking && (
            <div className="space-y-1">
              <div className="text-[11px] font-medium text-muted-foreground">Thinking</div>
              <div className="max-h-64 overflow-y-auto whitespace-pre-wrap rounded-md border border-border/60 bg-background/80 px-2.5 py-2 text-xs leading-relaxed text-muted-foreground">
                {trimmedThinking}
              </div>
            </div>
          )}
          {invocations.length > 0 && (
            <div className="space-y-1">
              <div className="text-[11px] font-medium text-muted-foreground">Tool calls</div>
              <div className="max-h-80 space-y-1.5 overflow-y-auto pr-0.5">
                {invocations.map((inv) => (
                  <ToolInvocationCard
                    key={inv.id}
                    invocation={inv}
                    onOpenArtifact={onOpenArtifact}
                  />
                ))}
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

export function ToolInvocationCard({
  invocation,
  onOpenArtifact,
}: {
  invocation: ToolInvocation;
  onOpenArtifact: (artifactId: string) => void;
}) {
  const isFailure = invocation.status === "failed" || invocation.status === "rejected";
  const isDone = invocation.status === "completed";

  return (
    <div className="mx-auto w-full max-w-2xl rounded-xl border border-border/80 bg-background/90 px-3.5 py-2.5 text-xs shadow-xs">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 flex-wrap items-center gap-2 font-medium">
          <Wrench className="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
          <span className="break-all font-mono">{invocation.tool_name}</span>
          <span className="inline-flex items-center rounded-full border border-border px-2 py-0.5 text-[10px] font-medium text-muted-foreground">
            {invocation.tool_source}
          </span>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <span
            className={cn(
              "inline-flex items-center rounded-full px-2 py-0.5 text-[10px] font-medium",
              isFailure
                ? "bg-destructive/15 text-destructive"
                : isDone
                  ? "bg-secondary text-secondary-foreground"
                  : "bg-primary/15 text-primary",
            )}
          >
            {invocation.status}
          </span>
          {invocation.artifact_id && (
            <GlassButton
              type="button"
              size="sm"
              icon={<FileText className="h-3 w-3" aria-hidden="true" />}
              iconPosition="start"
              onClick={() => onOpenArtifact(invocation.artifact_id!)}
              className="h-7 px-2.5 text-xs"
            >
              Loom
            </GlassButton>
          )}
        </div>
      </div>
      {invocation.result_summary && (
        <div className="mt-1.5 line-clamp-3 whitespace-pre-wrap font-mono text-[11px] text-muted-foreground">
          {invocation.result_summary}
        </div>
      )}
    </div>
  );
}

export function ApprovalRequestCard({
  invocation,
  stale = false,
  onResolve,
}: {
  invocation: ToolInvocation;
  stale?: boolean;
  onResolve: (invocationId: string, decision: "approve" | "reject", reason: string) => Promise<void>;
}) {
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async (decision: "approve" | "reject") => {
    if (stale) return;
    setBusy(true);
    try {
      await onResolve(invocation.id, decision, reason);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div
      className={cn(
        "mx-auto w-full max-w-2xl space-y-2.5 rounded-xl border p-4 text-xs shadow-xs",
        stale
          ? "border-border bg-muted/60 opacity-85"
          : "border-amber-500/50 bg-amber-500/8",
      )}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 flex-wrap items-center gap-2 text-sm font-semibold">
          <ShieldAlert className="h-4 w-4 shrink-0 text-amber-500" aria-hidden="true" />
          <span>Approval Required:</span>
          <code className="break-all font-mono">{invocation.tool_name}</code>
        </div>
        <div className="flex items-center gap-1.5">
          {stale && (
            <span className="inline-flex items-center rounded-full border border-border bg-background px-2 py-0.5 text-[10px] font-medium text-muted-foreground">
              Superseded turn
            </span>
          )}
          <span className="inline-flex items-center rounded-full border border-border px-2 py-0.5 text-[10px] font-medium text-muted-foreground">
            {invocation.gate_mode}
          </span>
        </div>
      </div>
      {stale && (
        <p className="text-[11px] text-muted-foreground">
          This request belongs to an earlier turn and can no longer be resumed.
        </p>
      )}
      {invocation.decision_reason && (
        <div className="text-muted-foreground">{invocation.decision_reason}</div>
      )}
      <pre className="max-h-36 overflow-auto rounded-md border border-border bg-background p-2.5 font-mono text-[11px]">
        {invocation.args_json}
      </pre>
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
        <GlassInput
          size="sm"
          placeholder="Optional note / rejection reason"
          aria-label="Approval note or rejection reason"
          value={reason}
          disabled={busy || stale}
          onValueChange={setReason}
          className="w-full flex-1"
        />
        <div className="flex shrink-0 items-center justify-end gap-2">
          <GlassButton
            type="button"
            size="sm"
            material="tinted"
            icon={<Check aria-hidden="true" />}
            iconPosition="start"
            disabled={busy || stale}
            onClick={() => void submit("approve")}
            className={GLASS_PRIMARY_CLASS}
          >
            Approve
          </GlassButton>
          <GlassButton
            type="button"
            size="sm"
            material="tinted"
            icon={<X aria-hidden="true" />}
            iconPosition="start"
            disabled={busy || stale}
            onClick={() => void submit("reject")}
            className={GLASS_DANGER_CLASS}
          >
            Reject
          </GlassButton>
        </div>
      </div>
    </div>
  );
}

export function UserQuestionCard({
  question,
  stale = false,
  onAnswer,
}: {
  question: UserQuestion;
  stale?: boolean;
  onAnswer: (questionId: string, answerText: string) => Promise<void>;
}) {
  const [freeform, setFreeform] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async (text: string) => {
    if (stale || !text.trim()) return;
    setBusy(true);
    try {
      await onAnswer(question.id, text.trim());
    } finally {
      setBusy(false);
    }
  };

  return (
    <div
      className={cn(
        "mx-auto w-full max-w-2xl space-y-3 rounded-xl border p-4 text-xs shadow-xs",
        stale ? "border-border bg-muted/60 opacity-85" : "border-primary/40 bg-primary/8",
      )}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-sm font-semibold">
          <HelpCircle className="h-4 w-4 text-primary" aria-hidden="true" />
          <span>Question from Character</span>
        </div>
        {stale && (
          <span className="inline-flex items-center rounded-full border border-border bg-background px-2 py-0.5 text-[10px] font-medium text-muted-foreground">
            Superseded turn
          </span>
        )}
      </div>
      {stale && (
        <p className="text-[11px] text-muted-foreground">
          This question belongs to an earlier turn and can no longer be resumed.
        </p>
      )}
      <div className="text-sm leading-relaxed">{question.prompt}</div>
      {question.choices && question.choices.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {question.choices.map((c) => (
            <GlassButton
              key={c}
              type="button"
              size="sm"
              disabled={busy || stale}
              onClick={() => void submit(c)}
            >
              {c}
            </GlassButton>
          ))}
        </div>
      )}
      {question.allow_freeform && (
        <div className="flex items-center gap-2">
          <GlassInput
            size="sm"
            placeholder="Write a custom response…"
            aria-label="Custom response"
            value={freeform}
            disabled={busy || stale}
            onValueChange={setFreeform}
            className="w-full flex-1"
          />
          <GlassButton
            type="button"
            size="sm"
            material="tinted"
            disabled={busy || stale || !freeform.trim()}
            onClick={() => void submit(freeform)}
            className={GLASS_PRIMARY_CLASS}
          >
            Reply
          </GlassButton>
        </div>
      )}
    </div>
  );
}

function LoomArtifactViewer({
  client,
  artifactId,
}: {
  client: QClient;
  artifactId: string;
}) {
  const [offset, setOffset] = useState(0);
  const [state, setState] = useState<{
    loadedOffset: number;
    data: ArtifactReadResponse | null;
    error: string;
  }>({
    loadedOffset: -1,
    data: null,
    error: "",
  });

  useEffect(() => {
    let active = true;
    void client
      .getArtifact(artifactId, offset, 32768)
      .then((res) => {
        if (active) setState({ loadedOffset: offset, data: res, error: "" });
      })
      .catch((err) => {
        if (active) {
          setState({
            loadedOffset: offset,
            data: null,
            error: err instanceof Error ? err.message : "Failed to load artifact",
          });
        }
      });
    return () => {
      active = false;
    };
  }, [client, artifactId, offset]);

  const loading = state.loadedOffset !== offset;

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-hidden">
      <GlassDialogTitle>Loom Artifact {`loom://${artifactId}`}</GlassDialogTitle>
      <GlassDialogDescription>
        {state.data
          ? `${state.data.artifact.media_type} · ${state.data.artifact.byte_size} bytes · offset ${offset}`
          : loading
            ? "Loading immutable artifact…"
            : "Artifact details"}
      </GlassDialogDescription>

      {state.error && <div className="text-xs text-destructive">{state.error}</div>}

      {state.data && (
        <>
          <div className="h-[55dvh] min-h-0 overflow-y-auto rounded-xl border border-border bg-background/90 p-3 sm:h-[420px]">
            <pre className="whitespace-pre-wrap font-mono text-xs">{state.data.content}</pre>
          </div>
          <div className="flex items-center justify-between text-xs">
            <GlassButton
              type="button"
              size="sm"
              disabled={offset <= 0 || loading}
              onClick={() => setOffset((prev) => Math.max(0, prev - 32768))}
            >
              Previous 32 KiB
            </GlassButton>
            <GlassButton
              type="button"
              size="sm"
              disabled={!state.data.truncated || loading}
              onClick={() => setOffset((prev) => prev + 32768)}
            >
              Next 32 KiB
            </GlassButton>
          </div>
        </>
      )}
    </div>
  );
}

export function LoomArtifactDrawer({
  client,
  artifactId,
  onClose,
}: {
  client: QClient;
  artifactId: string | null;
  onClose: () => void;
}) {
  return (
    <GlassDialog open={Boolean(artifactId)} onOpenChange={(open) => !open && onClose()}>
      <GlassDialogContent className="flex w-[min(48rem,calc(100%-2rem))] flex-col overflow-hidden">
        {artifactId && (
          <LoomArtifactViewer key={artifactId} client={client} artifactId={artifactId} />
        )}
      </GlassDialogContent>
    </GlassDialog>
  );
}
