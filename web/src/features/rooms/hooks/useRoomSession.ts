import { useCallback, useEffect, useReducer, useRef } from "react";
import { QAPIError, type QClient } from "@/client/api";
import { subscribeRoomStream } from "@/client/sse";
import type {
  MessageBubble,
  RoomDetail,
  RoomMember,
  RoomMemoriesResponse,
  ToolInvocation,
  UsageSummary,
  UserQuestion,
} from "@/client/types";
import { mergeToolInvocations } from "@/features/rooms/timelineActivity";
import { createRequestId } from "@/lib/requestId";

export interface StreamingBubble {
  messageId: string;
  actorId: string;
  actorName: string;
  content: string;
}

export interface ThinkingStream {
  turnId: string;
  actorId: string;
  actorName: string;
  content: string;
}

export interface RoomSessionState {
  roomId: string;
  detail: RoomDetail | null;
  messages: MessageBubble[];
  nextBeforeSeq: number | undefined;
  memories: RoomMemoriesResponse | null;
  roomUsage: UsageSummary | null;
  toolInvocations: ToolInvocation[];
  pendingApprovals: ToolInvocation[];
  pendingQuestions: UserQuestion[];
  streaming: StreamingBubble | null;
  liveThinking: ThinkingStream | null;
  actorPhase: string;
  workspaceRevision: number;
  compacting: boolean;
  compactionNotice: string;
  busySubmit: boolean;
  errorMsg: string;
}

export type RoomSessionAction =
  | {
      type: "snapshot.loaded";
      detail: RoomDetail;
      messages: MessageBubble[];
      nextBeforeSeq?: number;
      memories: RoomMemoriesResponse;
      toolInvocations: ToolInvocation[];
      applyPending: boolean;
    }
  | { type: "usage.loaded"; usage: UsageSummary | null }
  | {
      type: "older_messages.loaded";
      messages: MessageBubble[];
      nextBeforeSeq?: number;
      toolInvocations?: ToolInvocation[];
    }
  | {
      type: "turn.started";
      turnId: string;
      messages?: MessageBubble[];
      nextBeforeSeq?: number;
      toolInvocations?: ToolInvocation[];
    }
  | { type: "actor.status"; phase: string }
  | {
      type: "thinking.delta";
      turnId: string;
      actorId: string;
      actorName?: string;
      delta: string;
      promotedFrom?: string;
    }
  | { type: "bubble.delta"; messageId: string; actorId: string; delta: string }
  | { type: "bubble.completed"; message: MessageBubble }
  | {
      type: "tool.started";
      invocationId: string;
      turnId: string;
      actorId: string;
      toolName: string;
      gateMode?: ToolInvocation["gate_mode"];
    }
  | { type: "tool.progress"; invocationId: string; message: string }
  | { type: "tool.completed"; invocation: ToolInvocation }
  | { type: "approval.required"; invocation: ToolInvocation }
  | { type: "approval.resolved"; invocationId: string; resumeTurn?: boolean }
  | { type: "question.required"; question: UserQuestion }
  | { type: "question.resolved"; questionId: string; resumeTurn?: boolean }
  | { type: "turn.intercepted" }
  | { type: "turn.ended" }
  | { type: "turn.retrying" }
  | { type: "sse.connected" }
  | { type: "submit.start" }
  | { type: "submit.end" }
  | { type: "compaction.start" }
  | { type: "compaction.done"; notice?: string; error?: string }
  | { type: "error.set"; message: string }
  | { type: "error.clear" };

export function createInitialRoomSessionState(roomId: string): RoomSessionState {
  return {
    roomId,
    detail: null,
    messages: [],
    nextBeforeSeq: undefined,
    memories: null,
    roomUsage: null,
    toolInvocations: [],
    pendingApprovals: [],
    pendingQuestions: [],
    streaming: null,
    liveThinking: null,
    actorPhase: "",
    workspaceRevision: 0,
    compacting: false,
    compactionNotice: "",
    busySubmit: false,
    errorMsg: "",
  };
}

function resolveMemberName(members: RoomMember[] | undefined, actorId: string): string {
  return members?.find((m) => m.character_id === actorId)?.character_snapshot.name ?? "Character";
}

export function roomSessionReducer(
  state: RoomSessionState,
  action: RoomSessionAction,
): RoomSessionState {
  switch (action.type) {
    case "snapshot.loaded":
      return {
        ...state,
        detail: action.detail,
        messages: action.messages,
        nextBeforeSeq: action.nextBeforeSeq,
        memories: action.memories,
        toolInvocations: action.toolInvocations,
        ...(action.applyPending
          ? {
              pendingApprovals: action.detail.pending_approvals ?? [],
              pendingQuestions: action.detail.pending_questions ?? [],
            }
          : {}),
      };

    case "usage.loaded":
      return { ...state, roomUsage: action.usage };

    case "older_messages.loaded": {
      const seen = new Set(state.messages.map((m) => m.id));
      const mergedMessages = [
        ...action.messages.filter((m) => !seen.has(m.id)),
        ...state.messages,
      ];
      return {
        ...state,
        messages: mergedMessages,
        nextBeforeSeq: action.nextBeforeSeq,
        toolInvocations: action.toolInvocations?.length
          ? mergeToolInvocations(state.toolInvocations, action.toolInvocations)
          : state.toolInvocations,
      };
    }

    case "turn.started":
      return {
        ...state,
        pendingApprovals: state.pendingApprovals.filter((inv) => inv.turn_id === action.turnId),
        pendingQuestions: state.pendingQuestions.filter((q) => q.turn_id === action.turnId),
        actorPhase: "starting",
        detail: state.detail ? { ...state.detail, active_turn: true } : state.detail,
        messages: action.messages ?? state.messages,
        nextBeforeSeq: action.messages ? action.nextBeforeSeq : state.nextBeforeSeq,
        toolInvocations: action.toolInvocations
          ? mergeToolInvocations(state.toolInvocations, action.toolInvocations)
          : state.toolInvocations,
      };

    case "actor.status":
      return { ...state, actorPhase: action.phase };

    case "thinking.delta": {
      const streaming =
        action.promotedFrom && state.streaming?.messageId === action.promotedFrom
          ? null
          : state.streaming;
      if (!action.delta) {
        return streaming === state.streaming ? state : { ...state, streaming };
      }
      const actorName = action.actorName || resolveMemberName(state.detail?.members, action.actorId);
      const prev = state.liveThinking;
      let nextThinking: ThinkingStream;
      if (prev && prev.turnId === action.turnId && prev.actorId === action.actorId) {
        const sep =
          action.promotedFrom && prev.content.trim() && !prev.content.endsWith("\n")
            ? "\n\n"
            : "";
        nextThinking = { ...prev, content: prev.content + sep + action.delta };
      } else {
        nextThinking = {
          turnId: action.turnId,
          actorId: action.actorId,
          actorName,
          content: action.delta,
        };
      }
      return { ...state, streaming, liveThinking: nextThinking };
    }

    case "bubble.delta": {
      if (!action.messageId || !action.delta) return state;
      const prev = state.streaming;
      const streaming: StreamingBubble =
        prev && prev.messageId === action.messageId
          ? { ...prev, content: prev.content + action.delta }
          : {
              messageId: action.messageId,
              actorId: action.actorId,
              actorName: resolveMemberName(state.detail?.members, action.actorId),
              content: action.delta,
            };
      return { ...state, streaming };
    }

    case "bubble.completed": {
      const msg = action.message;
      const streaming = state.streaming?.messageId === msg.id ? null : state.streaming;
      const liveThinking =
        state.liveThinking &&
        state.liveThinking.turnId === msg.turn_id &&
        state.liveThinking.actorId === msg.author_id
          ? null
          : state.liveThinking;
      const exists = state.messages.some((existing) => existing.id === msg.id);
      return {
        ...state,
        streaming,
        liveThinking,
        messages: exists ? state.messages : [...state.messages, msg],
      };
    }

    case "tool.started": {
      const streaming =
        action.actorId && state.streaming?.actorId === action.actorId ? null : state.streaming;
      if (!action.invocationId) {
        return streaming === state.streaming ? state : { ...state, streaming };
      }
      const exists = state.toolInvocations.some((i) => i.id === action.invocationId);
      const toolInvocations = exists
        ? state.toolInvocations
        : mergeToolInvocations(state.toolInvocations, [
            {
              id: action.invocationId,
              turn_id: action.turnId,
              room_id: state.roomId,
              actor_id: action.actorId,
              call_id: "",
              tool_name: action.toolName || "tool",
              tool_source: "builtin",
              args_json: "{}",
              gate_mode: action.gateMode ?? "auto-detection",
              status: "running",
              created_at: Date.now(),
              updated_at: Date.now(),
            },
          ]);
      return { ...state, streaming, toolInvocations };
    }

    case "tool.progress":
      if (!action.invocationId || !action.message) return state;
      return {
        ...state,
        toolInvocations: state.toolInvocations.map((i) =>
          i.id === action.invocationId ? { ...i, result_summary: action.message } : i,
        ),
      };

    case "tool.completed":
      return {
        ...state,
        toolInvocations: mergeToolInvocations(state.toolInvocations, [action.invocation]),
        workspaceRevision: state.workspaceRevision + 1,
      };

    case "approval.required":
      return {
        ...state,
        actorPhase: "awaiting_approval",
        detail: state.detail ? { ...state.detail, active_turn: false } : state.detail,
        pendingApprovals: state.pendingApprovals.some((i) => i.id === action.invocation.id)
          ? state.pendingApprovals
          : [...state.pendingApprovals, action.invocation],
      };

    case "approval.resolved":
      return {
        ...state,
        pendingApprovals: state.pendingApprovals.filter((i) => i.id !== action.invocationId),
        actorPhase: action.resumeTurn ? state.actorPhase : "resuming",
        detail:
          action.resumeTurn && state.detail
            ? { ...state.detail, active_turn: true }
            : state.detail,
      };

    case "question.required":
      return {
        ...state,
        actorPhase: "awaiting_user",
        detail: state.detail ? { ...state.detail, active_turn: false } : state.detail,
        pendingQuestions: state.pendingQuestions.some((q) => q.id === action.question.id)
          ? state.pendingQuestions
          : [...state.pendingQuestions, action.question],
      };

    case "question.resolved":
      return {
        ...state,
        pendingQuestions: state.pendingQuestions.filter((q) => q.id !== action.questionId),
        actorPhase: action.resumeTurn ? state.actorPhase : "resuming",
        detail:
          action.resumeTurn && state.detail
            ? { ...state.detail, active_turn: true }
            : state.detail,
      };

    case "turn.intercepted":
      return { ...state, streaming: null, liveThinking: null };

    case "turn.ended":
      return {
        ...state,
        workspaceRevision: state.workspaceRevision + 1,
        streaming: null,
        liveThinking: null,
        actorPhase: "",
      };

    case "turn.retrying":
      return {
        ...state,
        errorMsg: "",
        detail: state.detail ? { ...state.detail, active_turn: true } : state.detail,
      };

    case "sse.connected":
      return { ...state, workspaceRevision: state.workspaceRevision + 1 };

    case "submit.start":
      return { ...state, errorMsg: "", busySubmit: true };

    case "submit.end":
      return { ...state, busySubmit: false };

    case "compaction.start":
      return { ...state, compacting: true, compactionNotice: "", errorMsg: "" };

    case "compaction.done":
      return {
        ...state,
        compacting: false,
        compactionNotice: action.notice ?? state.compactionNotice,
        errorMsg: action.error ?? state.errorMsg,
      };

    case "error.set":
      return { ...state, errorMsg: action.message };

    case "error.clear":
      return { ...state, errorMsg: "" };
  }
}

export function useRoomSession(client: QClient, roomId: string, refreshTick = 0) {
  const [state, dispatch] = useReducer(roomSessionReducer, roomId, createInitialRoomSessionState);
  const seqRef = useRef(0);
  const pendingVersionRef = useRef(0);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const loadRoomState = useCallback(async () => {
    if (!roomId) return;
    const seq = ++seqRef.current;
    const pendingVersion = pendingVersionRef.current;
    try {
      const roomSnapshotPromise = Promise.all([
        client.getRoom(roomId),
        client.listMessages(roomId, { limit: 100 }),
        client.getRoomMemories(roomId),
      ]).then(([detail, msgRes, memories]) => {
        if (!mountedRef.current || seq !== seqRef.current) return;
        dispatch({
          type: "snapshot.loaded",
          detail,
          messages: msgRes.items,
          nextBeforeSeq: msgRes.next_before_seq,
          memories,
          toolInvocations: mergeToolInvocations(
            msgRes.tool_invocations ?? [],
            detail.active_tool_invocations ?? [],
          ),
          applyPending: pendingVersion === pendingVersionRef.current,
        });
      });

      const [, usage] = await Promise.all([
        roomSnapshotPromise,
        client.getRoomUsage(roomId).catch(() => null),
      ]);
      if (!mountedRef.current || seq !== seqRef.current) return;
      dispatch({ type: "usage.loaded", usage });
    } catch (err) {
      if (!mountedRef.current || seq !== seqRef.current) return;
      dispatch({
        type: "error.set",
        message: err instanceof Error ? err.message : "Failed to load room",
      });
    }
  }, [client, roomId]);

  useEffect(() => {
    if (!roomId) return;
    const initialTimer = window.setTimeout(() => {
      void loadRoomState();
    }, 0);

    const unsubscribe = subscribeRoomStream(roomId, {
      onConnect: () => {
        if (!mountedRef.current) return;
        dispatch({ type: "sse.connected" });
        void loadRoomState();
      },
      onEvent: (ev) => {
        if (!mountedRef.current) return;
        const payload = (ev.data ?? {}) as Record<string, unknown>;
        switch (ev.event) {
          case "turn.started": {
            const turnId = String(payload.turn_id ?? "");
            pendingVersionRef.current++;
            dispatch({ type: "turn.started", turnId });
            void client
              .listMessages(roomId, { limit: 100 })
              .then((res) => {
                if (!mountedRef.current) return;
                dispatch({
                  type: "turn.started",
                  turnId,
                  messages: res.items,
                  nextBeforeSeq: res.next_before_seq,
                  toolInvocations: res.tool_invocations,
                });
              })
              .catch(() => {
                // Keep live stream state if snapshot refresh fails.
              });
            break;
          }
          case "actor.status":
            dispatch({
              type: "actor.status",
              phase: typeof payload.phase === "string" ? payload.phase : "",
            });
            break;
          case "thinking.delta":
            dispatch({
              type: "thinking.delta",
              turnId: String(payload.turn_id ?? ""),
              actorId: String(payload.actor_id ?? ""),
              actorName:
                typeof payload.actor_name === "string" && payload.actor_name
                  ? payload.actor_name
                  : undefined,
              delta: String(payload.delta ?? ""),
              promotedFrom:
                typeof payload.promoted_from_message_id === "string"
                  ? payload.promoted_from_message_id
                  : undefined,
            });
            break;
          case "bubble.delta":
            dispatch({
              type: "bubble.delta",
              messageId: String(payload.message_id ?? ""),
              actorId: String(payload.actor_id ?? ""),
              delta: String(payload.delta ?? ""),
            });
            break;
          case "bubble.completed": {
            const msg = payload.message as MessageBubble | undefined;
            if (msg?.id) dispatch({ type: "bubble.completed", message: msg });
            break;
          }
          case "tool.started":
            dispatch({
              type: "tool.started",
              invocationId: String(payload.invocation_id ?? ""),
              turnId: String(payload.turn_id ?? ""),
              actorId: String(payload.actor_id ?? ""),
              toolName: String(payload.tool_name ?? "tool"),
              gateMode: payload.gate_mode as ToolInvocation["gate_mode"] | undefined,
            });
            break;
          case "tool.progress":
            dispatch({
              type: "tool.progress",
              invocationId: String(payload.invocation_id ?? ""),
              message: String(payload.message ?? ""),
            });
            break;
          case "tool.completed": {
            const inv = payload.invocation as ToolInvocation | undefined;
            if (inv?.id) dispatch({ type: "tool.completed", invocation: inv });
            break;
          }
          case "actor.goals_updated":
          case "room.compacted":
            void loadRoomState();
            break;
          case "approval.required": {
            const inv = payload.invocation as ToolInvocation | undefined;
            if (!inv?.id) break;
            pendingVersionRef.current++;
            dispatch({ type: "approval.required", invocation: inv });
            break;
          }
          case "approval.resolved":
            pendingVersionRef.current++;
            dispatch({
              type: "approval.resolved",
              invocationId: String(payload.invocation_id ?? ""),
            });
            break;
          case "question.required": {
            const q = payload.question as UserQuestion | undefined;
            if (!q?.id) break;
            pendingVersionRef.current++;
            dispatch({ type: "question.required", question: q });
            break;
          }
          case "question.resolved":
            pendingVersionRef.current++;
            dispatch({
              type: "question.resolved",
              questionId: String(payload.question_id ?? ""),
            });
            break;
          case "turn.intercepted":
            dispatch({ type: "turn.intercepted" });
            break;
          case "turn.completed":
          case "turn.failed":
            dispatch({ type: "turn.ended" });
            void loadRoomState();
            break;
        }
      },
    });

    return () => {
      window.clearTimeout(initialTimer);
      unsubscribe();
    };
  }, [client, loadRoomState, roomId]);

  useEffect(() => {
    if (refreshTick > 0) {
      void loadRoomState();
    }
  }, [refreshTick, loadRoomState]);

  const loadOlder = useCallback(async () => {
    if (!roomId || !state.nextBeforeSeq) return;
    try {
      const older = await client.listMessages(roomId, {
        before_seq: state.nextBeforeSeq,
        limit: 50,
      });
      if (!mountedRef.current) return;
      dispatch({
        type: "older_messages.loaded",
        messages: older.items,
        nextBeforeSeq: older.next_before_seq,
        toolInvocations: older.tool_invocations,
      });
    } catch (err) {
      if (!mountedRef.current) return;
      dispatch({
        type: "error.set",
        message: err instanceof Error ? err.message : "Failed to load older messages",
      });
    }
  }, [client, roomId, state.nextBeforeSeq]);

  const isActiveTurn = Boolean(state.detail?.active_turn);

  const sendOrCutIn = useCallback(
    async (text: string): Promise<boolean> => {
      const trimmed = text.trim();
      if (!roomId || !trimmed || state.busySubmit) return false;
      dispatch({ type: "submit.start" });
      try {
        if (isActiveTurn) {
          await client.interceptTurn(roomId, trimmed);
        } else {
          await client.submitTurn(roomId, {
            request_id: createRequestId(),
            text: trimmed,
          });
        }
        return true;
      } catch (err) {
        if (mountedRef.current) {
          dispatch({
            type: "error.set",
            message:
              err instanceof QAPIError
                ? `${err.code}: ${err.message}`
                : err instanceof Error
                  ? err.message
                  : "Failed to submit",
          });
        }
        return false;
      } finally {
        if (mountedRef.current) dispatch({ type: "submit.end" });
      }
    },
    [client, roomId, state.busySubmit, isActiveTurn],
  );

  const stopTurn = useCallback(async () => {
    if (!roomId) return;
    try {
      await client.interceptTurn(roomId, "");
    } catch (err) {
      if (!mountedRef.current) return;
      dispatch({
        type: "error.set",
        message: err instanceof Error ? err.message : "Failed to stop turn",
      });
    }
  }, [client, roomId]);

  const retryTurn = useCallback(
    async (turnId: string) => {
      if (!roomId) return;
      try {
        await client.retryTurn(roomId, turnId);
        if (!mountedRef.current) return;
        dispatch({ type: "turn.retrying" });
      } catch (err) {
        if (!mountedRef.current) return;
        dispatch({
          type: "error.set",
          message: err instanceof Error ? err.message : "Failed to retry turn",
        });
      }
    },
    [client, roomId],
  );

  const compactRoom = useCallback(async () => {
    if (!roomId || state.detail?.room.id !== roomId || state.detail.active_turn || state.compacting) {
      return;
    }
    dispatch({ type: "compaction.start" });
    try {
      const { results } = await client.compactRoom(roomId);
      if (!mountedRef.current) return;
      const compacted = results.some((result) => result.compacted);
      const errors = results.flatMap(({ character_name, error }) =>
        error ? [`${character_name}: ${error}`] : [],
      );
      dispatch({
        type: "compaction.done",
        notice: compacted
          ? "Room context compacted."
          : errors.length === 0
            ? "No room context needed compaction."
            : undefined,
        error: errors.length > 0 ? errors.join("; ") : undefined,
      });
      void loadRoomState();
    } catch (err) {
      if (!mountedRef.current) return;
      dispatch({
        type: "compaction.done",
        error: err instanceof Error ? err.message : "Failed to compact room context",
      });
    }
  }, [client, loadRoomState, roomId, state.compacting, state.detail]);

  const resolveApproval = useCallback(
    async (invocationId: string, decision: "approve" | "reject", reason: string) => {
      if (!roomId) return;
      dispatch({ type: "error.clear" });
      try {
        await client.resolveApproval(roomId, invocationId, decision, reason);
        if (!mountedRef.current) return;
        pendingVersionRef.current++;
        dispatch({ type: "approval.resolved", invocationId, resumeTurn: true });
      } catch (err) {
        if (!mountedRef.current) return;
        dispatch({
          type: "error.set",
          message: err instanceof Error ? err.message : "Failed to resolve approval",
        });
      }
    },
    [client, roomId],
  );

  const answerQuestion = useCallback(
    async (questionId: string, answerText: string) => {
      if (!roomId) return;
      dispatch({ type: "error.clear" });
      try {
        await client.resolveQuestion(roomId, questionId, answerText);
        if (!mountedRef.current) return;
        pendingVersionRef.current++;
        dispatch({ type: "question.resolved", questionId, resumeTurn: true });
      } catch (err) {
        if (!mountedRef.current) return;
        dispatch({
          type: "error.set",
          message: err instanceof Error ? err.message : "Failed to submit answer",
        });
      }
    },
    [client, roomId],
  );

  return {
    state,
    reload: loadRoomState,
    loadOlder,
    sendOrCutIn,
    stopTurn,
    retryTurn,
    compactRoom,
    resolveApproval,
    answerQuestion,
    clearError: () => dispatch({ type: "error.clear" }),
  };
}
