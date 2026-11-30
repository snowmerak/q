import type { ComponentProps } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { RoomDetail, RoomMember, UsageSummary } from "@/client/types";
import { RoomInspectorBody } from "./RoomInspectorBody";

const member: RoomMember = {
  room_id: "room-1",
  character_id: "char-1",
  character_snapshot: { id: "char-1", name: "Ari", version: 1, created_at: 0, updated_at: 0 },
  base_speed: 1,
  actor_state: { self: { valence: 0, activation: 0, stressed: false }, values_revision: 0 },
  active: true,
  joined_at: 0,
};

const detail: RoomDetail = {
  room: {
    id: "room-1",
    title: "Library",
    mode: "direct",
    persona_id: "persona-1",
    persona_snapshot: {
      id: "persona-1", name: "Reader", is_default: true, version: 1, created_at: 0, updated_at: 0,
    },
    max_turns_per_input: 1,
    context_version: 1,
    version: 1,
    created_at: 0,
    updated_at: 0,
  },
  members: [member],
  turns: [],
  pending_approvals: [],
  pending_questions: [],
  active_turn: false,
};

function renderInspector(props: Partial<ComponentProps<typeof RoomInspectorBody>> = {}) {
  return renderToStaticMarkup(
    <RoomInspectorBody
      detail={detail}
      primaryMember={member}
      memories={null}
      onSelectMember={() => {}}
      {...props}
    />,
  );
}

describe("RoomInspectorBody", () => {
  it("groups active and cleared goals by horizon and shows the goals revision", () => {
    const primaryMember: RoomMember = {
      ...member,
      actor_state: {
        ...member.actor_state,
        goals_revision: 7,
        goals: [
          { id: "g1", horizon: "long", status: "active", text: "Restore the library", created_at: 1 },
          { id: "g2", horizon: "long", status: "cleared", text: "Find the architect", created_at: 1 },
          { id: "g3", horizon: "medium", status: "active", text: "Catalog the books", created_at: 1 },
          { id: "g4", horizon: "medium", status: "cleared", text: "Unlock the office", created_at: 1 },
        ],
      },
    };
    const html = renderInspector({ detail: { ...detail, members: [primaryMember] }, primaryMember });

    expect(html).toMatch(/>Goals<\/span><[^>]+>rev 7</);
    expect(html).toContain(">Long-term</h3>");
    expect(html).toContain(">Medium-term</h3>");
    const [longGoals, mediumGoals] = html.split(">Medium-term</h3>");
    expect(longGoals).toMatch(/<span class="(?![^"]*line-through)[^"]*">Restore the library<\/span>/);
    expect(longGoals).toMatch(/<span class="[^"]*line-through[^"]*">Find the architect<\/span>/);
    expect(mediumGoals).toMatch(/<span class="(?![^"]*line-through)[^"]*">Catalog the books<\/span>/);
    expect(mediumGoals).toMatch(/<span class="[^"]*line-through[^"]*">Unlock the office<\/span>/);
    expect(longGoals).toContain(">cleared<");
    expect(mediumGoals).toContain(">cleared<");
  });

  it("shows usage totals, cache hit rate, and category and model breakdowns", () => {
    const totals = {
      calls: 3,
      prompt_tokens: 200,
      completion_tokens: 52,
      total_tokens: 252,
      cached_tokens: 100,
      cache_write_tokens: 0,
    };
    const roomUsage: UsageSummary = {
      room_id: "room-1",
      totals,
      by_category: [{ ...totals, category: "chat", total_tokens: 172 }],
      by_model: [{ ...totals, model: "test-model", total_tokens: 210 }],
    };
    const html = renderInspector({ roomUsage });

    expect(html).toContain("Token Usage &amp; Context");
    expect(html).toMatch(/>Calls<\/dt><dd[^>]*>3<\/dd>/);
    expect(html).toMatch(/>Input<\/dt><dd[^>]*>200<\/dd>/);
    expect(html).toMatch(/>Output<\/dt><dd[^>]*>52<\/dd>/);
    expect(html).toMatch(/>Total<\/dt><dd[^>]*>252<\/dd>/);
    expect(html).toMatch(/>Cached<\/dt><dd[^>]*>100 \(50\.0% hit rate\)<\/dd>/);
    expect(html).toContain("By Category");
    expect(html).toMatch(/>chat<\/dt><dd[^>]*>172 tokens<\/dd>/);
    expect(html).toContain("By Model");
    expect(html).toMatch(/>test-model<\/dt><dd[^>]*>210 tokens<\/dd>/);
  });

  it("shows empty goals and usage for a room without recorded activity", () => {
    const html = renderInspector({
      roomUsage: {
        totals: {
          calls: 0,
          prompt_tokens: 0,
          completion_tokens: 0,
          total_tokens: 0,
          cached_tokens: 0,
          cache_write_tokens: 0,
        },
        by_category: [],
        by_model: [],
      },
    });

    expect(html).toMatch(/>Goals<\/span><[^>]+>rev 0</);
    expect(html).toContain("No active goals recorded yet.");
    expect(html).toContain("No token usage recorded yet.");
    expect(html).not.toContain("hit rate");
  });

  it("disables Compact Context during an active turn or pending compaction", () => {
    const onCompact = () => {};
    expect(renderInspector({ onCompact, activeTurn: true })).toMatch(
      /<button[^>]*\bdisabled=""[^>]*>Compact Context<\/button>/,
    );
    expect(renderInspector({ onCompact, compacting: true })).toMatch(
      /<button[^>]*\bdisabled=""[^>]*>Compacting…<\/button>/,
    );
    expect(renderInspector({ onCompact })).toMatch(
      /<button(?![^>]*\bdisabled=)[^>]*>Compact Context<\/button>/,
    );
  });
});
