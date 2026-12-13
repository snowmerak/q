import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { QClient } from "@/client/api";
import type { RoomDetail, RoomMember, RoomSummary, ToolInvocation, UserQuestion } from "@/client/types";
import {
  ApprovalRequestCard,
  TurnActivityDisclosure,
  UserQuestionCard,
} from "@/features/tools/ToolCards";
import { ChatComposer } from "./components/ChatComposer";
import { RoomDeleteDialog } from "./components/RoomDeleteDialog";
import { RoomHeader } from "./components/RoomHeader";
import { RoomListPane } from "./components/RoomListPane";

const member: RoomMember = {
  room_id: "room-1",
  character_id: "char-1",
  character_snapshot: { id: "char-1", name: "Ari", version: 1, created_at: 0, updated_at: 0 },
  base_speed: 1,
  actor_state: { self: { valence: 0, activation: 0, stressed: false }, values_revision: 0 },
  active: true,
  joined_at: 0,
};

const roomSummary: RoomSummary = {
  room: {
    id: "room-1",
    title: "Library",
    mode: "direct",
    persona_id: "p1",
    persona_snapshot: {
      id: "p1",
      name: "Reader",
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
  members: [member],
};

const detail: RoomDetail = {
  ...roomSummary,
  turns: [],
  pending_approvals: [],
  pending_questions: [],
  active_turn: false,
};

const invocation: ToolInvocation = {
  id: "inv-1",
  turn_id: "t1",
  room_id: "room-1",
  actor_id: "char-1",
  call_id: "call-1",
  tool_name: "read_file",
  tool_source: "builtin",
  args_json: '{"path":"README.md"}',
  gate_mode: "request",
  status: "pending_approval",
  created_at: 0,
  updated_at: 0,
};

const question: UserQuestion = {
  id: "q-1",
  turn_id: "t1",
  room_id: "room-1",
  actor_id: "char-1",
  prompt: "Choose an option",
  choices: ["A", "B"],
  allow_freeform: true,
  status: "pending",
  created_at: 0,
};

describe("Phase 2 Rooms Liquid Glass components", () => {
  it("renders RoomListPane and RoomHeader cleanly", () => {
    const listHtml = renderToStaticMarkup(
      <RoomListPane
        rooms={[roomSummary]}
        selectedRoomId="room-1"
        mediaUrl={(id) => `/api/v1/media/${id}`}
        onSelectRoom={() => {}}
        onCreateClick={() => {}}
        onDeleteRequest={() => {}}
      />,
    );
    expect(listHtml).toContain("Library");
    expect(listHtml).toContain("Ari");
    expect(listHtml).toContain("data-glass-host");

    const headerHtml = renderToStaticMarkup(
      <RoomHeader
        detail={detail}
        activeMembers={[member]}
        primaryMember={member}
        activeTurn={false}
        actorPhase=""
        compacting={false}
        onOpenSettings={() => {}}
        onCompact={() => {}}
        onToggleInspector={() => {}}
      />,
    );
    expect(headerHtml).toContain("Room Settings");
    expect(headerHtml).toContain("Compact");
    expect(headerHtml).toContain("Show State");
  });

  it("renders ChatComposer in idle and active-turn modes", () => {
    const idleHtml = renderToStaticMarkup(
      <ChatComposer
        activeTurn={false}
        busySubmit={false}
        onSendOrCutIn={async () => true}
        onStop={() => {}}
      />,
    );
    expect(idleHtml).toContain("Send");

    const activeHtml = renderToStaticMarkup(
      <ChatComposer
        activeTurn={true}
        busySubmit={false}
        onSendOrCutIn={async () => true}
        onStop={() => {}}
      />,
    );
    expect(activeHtml).toContain("Cut-in");
    expect(activeHtml).toContain("Stop");

    const voiceHtml = renderToStaticMarkup(
      <ChatComposer
        client={new QClient()}
        activeTurn={false}
        busySubmit={false}
        asrEnabled={true}
        defaultVoiceSendMode="auto"
        vadMode="silero"
        silenceMs={1800}
        onSendOrCutIn={async () => true}
        onStop={() => {}}
      />,
    );
    expect(voiceHtml).toContain("Upload voice audio");
  });

  it("renders ToolCards including stale approval/question state and RoomDeleteDialog", () => {
    const disclosureHtml = renderToStaticMarkup(
      <TurnActivityDisclosure
        thinking="Checking docs"
        invocations={[{ ...invocation, status: "completed", artifact_id: "art-1" }]}
        onOpenArtifact={() => {}}
      />,
    );
    expect(disclosureHtml).toContain("1 tool call");

    const staleApprovalHtml = renderToStaticMarkup(
      <ApprovalRequestCard
        invocation={invocation}
        stale={true}
        onResolve={async () => {}}
      />,
    );
    expect(staleApprovalHtml).toContain("Superseded turn");

    const questionHtml = renderToStaticMarkup(
      <UserQuestionCard question={question} onAnswer={async () => {}} />,
    );
    expect(questionHtml).toContain("Choose an option");

    const deleteClosedHtml = renderToStaticMarkup(
      <RoomDeleteDialog room={null} onClose={() => {}} onConfirmDelete={async () => {}} />,
    );
    expect(deleteClosedHtml).toBe("");
  });
});
