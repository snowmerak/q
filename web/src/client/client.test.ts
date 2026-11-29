import { describe, expect, it } from "vitest";
import { QAPIError, QClient } from "./api";
import { createSSEParseState, parseSSEChunk } from "./sse";

describe("QClient", () => {
  it("parses structured API error JSON payloads into QAPIError", async () => {
    const client = new QClient({
      baseUrl: "http://127.0.0.1:17070",
      fetchFn: async () =>
        new Response(
          JSON.stringify({
            error: {
              code: "conflict",
              message: "request_id already exists with different input",
              retryable: false,
            },
          }),
          { status: 409, headers: { "Content-Type": "application/json" } },
        ),
    });

    await expect(
      client.submitTurn("room-1", { request_id: "req-1", text: "hi" }),
    ).rejects.toMatchObject({
      name: "QAPIError",
      status: 409,
      code: "conflict",
      retryable: false,
    });
  });

  it("handles 204 No Content cleanly on deletes", async () => {
    const client = new QClient({
      fetchFn: async () => new Response(null, { status: 204 }),
    });
    await expect(client.deleteRoom("r1")).resolves.toBeUndefined();
    expect(QAPIError).toBeDefined();
  });

  it("sends PATCH with expected_version on patchRoom", async () => {
    let seenMethod = "";
    let seenPath = "";
    let seenBody = "";
    const client = new QClient({
      fetchFn: async (input, init) => {
        seenPath = String(input);
        seenMethod = init?.method ?? "";
        seenBody = String(init?.body ?? "");
        return new Response(
          JSON.stringify({
            room: { id: "r1", title: "Updated", version: 2 },
            members: [],
            turns: [],
            pending_approvals: [],
            pending_questions: [],
            active_turn: false,
          }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        );
      },
    });
    const res = await client.patchRoom("r1", {
      expected_version: 1,
      title: "Updated",
      max_turns_per_input: 5,
    });
    expect(seenMethod).toBe("PATCH");
    expect(seenPath).toBe("/api/v1/rooms/r1");
    expect(JSON.parse(seenBody)).toEqual({
      expected_version: 1,
      title: "Updated",
      max_turns_per_input: 5,
    });
    expect(res.room.version).toBe(2);
  });

  it("encodes path and show_hidden query params on listDirectories", async () => {
    let seenUrl = "";
    const client = new QClient({
      fetchFn: async (input) => {
        seenUrl = String(input);
        return new Response(
          JSON.stringify({
            current_path: "/tmp/work",
            parent_path: "/tmp",
            separator: "/",
            restricted_to_allowed_roots: false,
            roots: [{ label: "Home", path: "/home/u" }],
            breadcrumbs: [
              { label: "/", path: "/" },
              { label: "tmp", path: "/tmp" },
              { label: "work", path: "/tmp/work" },
            ],
            entries: [{ name: ".git", path: "/tmp/work/.git", hidden: true }],
            truncated: false,
          }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        );
      },
    });
    const res = await client.listDirectories({ path: "/tmp/work", show_hidden: true });
    expect(seenUrl).toBe("/api/v1/fs/directories?path=%2Ftmp%2Fwork&show_hidden=1");
    expect(res.current_path).toBe("/tmp/work");
    expect(res.entries).toEqual([{ name: ".git", path: "/tmp/work/.git", hidden: true }]);
  });
});

describe("parseSSEChunk", () => {
  it("handles split chunks, ignores keepalive comments, and decodes JSON data", () => {
    const state = createSSEParseState();
    const first = parseSSEChunk(state, ": connected\n\nid: 7\nevent: bubble.del");
    expect(first).toHaveLength(0);

    const second = parseSSEChunk(
      state,
      'ta\ndata: {"turn_id":"t1","delta":"hello"}\n\n: keepalive\n\nid: 8\nevent: turn.completed\ndata: {"turn_id":"t1","status":"completed"}\n\n',
    );
    expect(second).toEqual([
      {
        id: "7",
        event: "bubble.delta",
        data: { turn_id: "t1", delta: "hello" },
      },
      {
        id: "8",
        event: "turn.completed",
        data: { turn_id: "t1", status: "completed" },
      },
    ]);
  });
});
