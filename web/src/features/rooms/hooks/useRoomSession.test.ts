import { describe, expect, it } from "vitest";
import type { MessageBubble, RoomDetail, ToolInvocation, UserQuestion } from "@/client/types";
import { createInitialRoomSessionState, roomSessionReducer } from "./useRoomSession";

function makeDetail(overrides: Partial<RoomDetail> = {}): RoomDetail {
  return {
    room: {
      id: "room-1",
      title: "Atelier",
      mode: "direct",
      persona_id: "p1",
      persona_snapshot: {
        id: "p1",
        name: "User",
        is_default: true,
        version: 1,
        created_at: 0,
        updated_at: 0,
      },
      max_turns_per_input: 1,
      context_version: 1,
      version: 1,
      created_at: 0,
      updated_at: 0,
    },
    members: [
      {
        room_id: "room-1",
        character_id: "char-1",
        character_snapshot: { id: "char-1", name: "Ari", version: 1, created_at: 0, updated_at: 0 },
        base_speed: 1,
        actor_state: { self: { valence: 0, activation: 0, stressed: false }, values_revision: 0 },
        active: true,
        joined_at: 0,
      },
    ],
    turns: [],
    pending_approvals: [],
    pending_questions: [],
    active_turn: false,
    ...overrides,
  };
}

function makeInvocation(id: string, turnId = "t1"): ToolInvocation {
  return {
    id,
    turn_id: turnId,
    room_id: "room-1",
    actor_id: "char-1",
    call_id: `call-${id}`,
    tool_name: "read_file",
    tool_source: "builtin",
    args_json: "{}",
    gate_mode: "auto-detection",
    status: "pending_approval",
    created_at: 1,
    updated_at: 1,
  };
}

function makeQuestion(id: string, turnId = "t1"): UserQuestion {
  return {
    id,
    turn_id: turnId,
    room_id: "room-1",
    actor_id: "char-1",
    prompt: "Proceed?",
    allow_freeform: true,
    status: "pending",
    created_at: 1,
  };
}

describe("roomSessionReducer", () => {
  it("respects applyPending=false when a stream event already updated pending items", () => {
    const invLive = makeInvocation("inv-live", "t2");
    let state = createInitialRoomSessionState("room-1");
    state = roomSessionReducer(state, { type: "approval.required", invocation: invLive });

    state = roomSessionReducer(state, {
      type: "snapshot.loaded",
      detail: makeDetail({ pending_approvals: [makeInvocation("inv-stale", "t1")] }),
      messages: [],
      memories: { memories: [], values: {}, values_revision: {} },
      toolInvocations: [],
      applyPending: false,
    });

    expect(state.pendingApprovals.map((i) => i.id)).toEqual(["inv-live"]);
  });

  it("handles thinking promotion, bubble streaming, and completion dedupe", () => {
    let state = createInitialRoomSessionState("room-1");
    state = roomSessionReducer(state, {
      type: "snapshot.loaded",
      detail: makeDetail(),
      messages: [],
      memories: { memories: [], values: {}, values_revision: {} },
      toolInvocations: [],
      applyPending: true,
    });

    state = roomSessionReducer(state, {
      type: "bubble.delta",
      messageId: "m1",
      actorId: "char-1",
      delta: "Draft ",
    });
    expect(state.streaming?.actorName).toBe("Ari");
    expect(state.streaming?.content).toBe("Draft ");

    state = roomSessionReducer(state, {
      type: "thinking.delta",
      turnId: "t1",
      actorId: "char-1",
      delta: "Wait, let me check.",
      promotedFrom: "m1",
    });
    expect(state.streaming).toBeNull();
    expect(state.liveThinking?.content).toBe("Wait, let me check.");

    const completed: MessageBubble = {
      id: "m1",
      room_id: "room-1",
      turn_id: "t1",
      seq: 1,
      role: "character",
      author_id: "char-1",
      author_name: "Ari",
      content: "Final answer",
      observed_by: [],
      created_at: 10,
    };
    state = roomSessionReducer(state, { type: "bubble.completed", message: completed });
    state = roomSessionReducer(state, { type: "bubble.completed", message: completed });

    expect(state.messages).toHaveLength(1);
    expect(state.liveThinking).toBeNull();
  });

  it("tracks tool lifecycle, approvals, questions, and older message deduplication", () => {
    let state = createInitialRoomSessionState("room-1");
    state = roomSessionReducer(state, {
      type: "tool.started",
      invocationId: "inv-1",
      turnId: "t1",
      actorId: "char-1",
      toolName: "run_command",
    });
    state = roomSessionReducer(state, {
      type: "tool.progress",
      invocationId: "inv-1",
      message: "50%",
    });
    expect(state.toolInvocations[0]?.result_summary).toBe("50%");

    state = roomSessionReducer(state, {
      type: "tool.completed",
      invocation: { ...makeInvocation("inv-1"), status: "completed" },
    });
    expect(state.workspaceRevision).toBe(1);
    expect(state.toolInvocations[0]?.status).toBe("completed");

    state = roomSessionReducer(state, {
      type: "question.required",
      question: makeQuestion("q-1", "t1"),
    });
    expect(state.actorPhase).toBe("awaiting_user");

    state = roomSessionReducer(state, {
      type: "question.resolved",
      questionId: "q-1",
      resumeTurn: true,
    });
    expect(state.pendingQuestions).toHaveLength(0);
    expect(state.detail).toBeNull();

    const m1: MessageBubble = {
      id: "m1",
      room_id: "room-1",
      turn_id: "t1",
      seq: 1,
      role: "user",
      author_id: "p1",
      author_name: "User",
      content: "Hi",
      observed_by: [],
      created_at: 1,
    };
    const m2: MessageBubble = { ...m1, id: "m2", seq: 2, content: "Hello" };
    state = roomSessionReducer(state, {
      type: "older_messages.loaded",
      messages: [m2],
      nextBeforeSeq: 1,
    });
    state = roomSessionReducer(state, {
      type: "older_messages.loaded",
      messages: [m1, m2],
      nextBeforeSeq: undefined,
    });
    expect(state.messages.map((m) => m.id)).toEqual(["m1", "m2"]);
  });
});
