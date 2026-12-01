import { describe, expect, it, vi } from "vitest";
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

  it("returns provider summaries and ACP capabilities from listModels", async () => {
    const provider = { id: "agy", prefix: "agy", enabled: true, type: "acp" };
    const acp = {
      available_modes: ["default", "plan"],
      default_mode: "default",
      agent_name: "agy",
      agent_version: "1.0.0",
    };
    const response = {
      models: [{ id: "agy/gemini", capabilities: { acp } }],
      default_roles: { chat_model: "agy/gemini" },
      providers: [provider],
    };
    const fetchFn = vi.fn<typeof fetch>().mockImplementation(async () => Response.json(response));
    const client = new QClient({ baseUrl: "http://q.local", fetchFn });

    const catalog = await client.listModels();
    expect(catalog.providers).toEqual([provider]);
    expect(catalog.models[0]?.capabilities?.acp).toEqual(acp);
    expect(catalog.default_roles).toEqual(response.default_roles);
    expect(fetchFn).toHaveBeenCalledOnce();
    const request = new Request(...fetchFn.mock.calls[0]);
    expect(request.url).toBe("http://q.local/api/v1/models");
    expect(request.method).toBe("GET");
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
      model_overrides: { acp_mode: "plan" },
    });
    expect(seenMethod).toBe("PATCH");
    expect(seenPath).toBe("/api/v1/rooms/r1");
    expect(JSON.parse(seenBody)).toEqual({
      expected_version: 1,
      title: "Updated",
      max_turns_per_input: 5,
      model_overrides: { acp_mode: "plan" },
    });
    expect(res.room.version).toBe(2);
  });

  it.each([
    { characterId: undefined, payload: {} },
    { characterId: "character-1", payload: { character_id: "character-1" } },
  ])("posts room compaction with character_id=$characterId", async ({ characterId, payload }) => {
    const response = {
      results: [
        {
          character_id: "character-1",
          character_name: "Ari",
          compacted: true,
          compacted_through_seq: 12,
        },
      ],
    };
    const fetchFn = vi.fn<typeof fetch>().mockImplementation(async () => Response.json(response));
    const client = new QClient({ baseUrl: "http://q.local", fetchFn });

    await expect(client.compactRoom("room/1", characterId)).resolves.toEqual(response);

    expect(fetchFn).toHaveBeenCalledOnce();
    const request = new Request(...fetchFn.mock.calls[0]);
    expect(request.url).toBe("http://q.local/api/v1/rooms/room%2F1/compact");
    expect(request.method).toBe("POST");
    expect(request.headers.get("Content-Type")).toBe("application/json");
    await expect(request.json()).resolves.toEqual(payload);
  });

  it.each([
    { path: "/api/v1/rooms/room%2F1/usage", roomId: "room/1" },
    { path: "/api/v1/usage", roomId: undefined },
  ])("gets usage from $path without a body", async ({ path, roomId }) => {
    const response = {
      ...(roomId ? { room_id: roomId } : {}),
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
    };
    const fetchFn = vi.fn<typeof fetch>().mockImplementation(async () => Response.json(response));
    const client = new QClient({ baseUrl: "http://q.local", fetchFn });

    const usage = roomId ? client.getRoomUsage(roomId) : client.getGlobalUsage();
    await expect(usage).resolves.toEqual(response);

    expect(fetchFn).toHaveBeenCalledOnce();
    const request = new Request(...fetchFn.mock.calls[0]);
    expect(request.url).toBe(`http://q.local${path}`);
    expect(request.method).toBe("GET");
    expect(request.body).toBeNull();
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
