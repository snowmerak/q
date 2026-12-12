import { describe, expect, it } from "vitest";
import { formatAppRoute, parseAppRoute, resolveEffectiveRoute } from "./route";

describe("parseAppRoute", () => {
  it("parses desktop section paths and sub-identifiers", () => {
    expect(parseAppRoute("/")).toEqual({ section: "rooms", mobilePrefix: "" });
    expect(parseAppRoute("/rooms")).toEqual({ section: "rooms", mobilePrefix: "" });
    expect(parseAppRoute("/rooms/room%201")).toEqual({
      section: "rooms",
      mobilePrefix: "",
      roomId: "room 1",
    });
    expect(parseAppRoute("/characters/char-42")).toEqual({
      section: "characters",
      mobilePrefix: "",
      characterTab: "characters",
      entityId: "char-42",
    });
    expect(parseAppRoute("/personas/p-7")).toEqual({
      section: "characters",
      mobilePrefix: "",
      characterTab: "personas",
      entityId: "p-7",
    });
    expect(parseAppRoute("/knowledge", "?tab=skills")).toEqual({
      section: "knowledge",
      mobilePrefix: "",
      knowledgeTab: "skills",
    });
    expect(parseAppRoute("/settings/tools")).toEqual({
      section: "settings",
      mobilePrefix: "",
      settingsTab: "tools",
    });
    expect(parseAppRoute("/settings/behavior")).toEqual({
      section: "settings",
      mobilePrefix: "",
      settingsTab: "behavior",
    });
    expect(parseAppRoute("/settings/asr")).toEqual({
      section: "settings",
      mobilePrefix: "",
      settingsTab: "asr",
    });
  });

  it("handles unknown routes, invalid tabs, and malformed percent encodings safely", () => {
    expect(parseAppRoute("/unknown/path")).toEqual({ section: "rooms", mobilePrefix: "" });
    expect(parseAppRoute("/rooms/%E0%A4%A")).toEqual({
      section: "rooms",
      mobilePrefix: "",
      roomId: "%E0%A4%A",
    });
    expect(parseAppRoute("/knowledge", "?tab=invalid")).toEqual({
      section: "knowledge",
      mobilePrefix: "",
      knowledgeTab: "docs",
    });
    expect(parseAppRoute("/settings/unknown")).toEqual({
      section: "settings",
      mobilePrefix: "",
      settingsTab: "providers",
    });
  });

  it("preserves /m and /mobile prefixes", () => {
    expect(parseAppRoute("/m")).toEqual({ section: "rooms", mobilePrefix: "/m" });
    expect(parseAppRoute("/m/rooms/r-1")).toEqual({
      section: "rooms",
      mobilePrefix: "/m",
      roomId: "r-1",
    });
    expect(parseAppRoute("/Mobile/settings/models")).toEqual({
      section: "settings",
      mobilePrefix: "/mobile",
      settingsTab: "models",
    });
  });
});

describe("formatAppRoute and resolveEffectiveRoute", () => {
  it("formats canonical URLs and round-trips", () => {
    expect(formatAppRoute({ section: "rooms", mobilePrefix: "" })).toBe("/rooms");
    expect(formatAppRoute({ section: "rooms", mobilePrefix: "", roomId: "a b" })).toBe(
      "/rooms/a%20b",
    );
    expect(
      formatAppRoute({
        section: "characters",
        mobilePrefix: "",
        characterTab: "personas",
        entityId: "p1",
      }),
    ).toBe("/personas/p1");
    expect(
      formatAppRoute({ section: "knowledge", mobilePrefix: "", knowledgeTab: "docs" }),
    ).toBe("/knowledge");
    expect(
      formatAppRoute({ section: "knowledge", mobilePrefix: "", knowledgeTab: "search" }),
    ).toBe("/knowledge?tab=search");
    expect(
      formatAppRoute({ section: "settings", mobilePrefix: "", settingsTab: "usage" }),
    ).toBe("/settings/usage");
    expect(
      formatAppRoute({ section: "settings", mobilePrefix: "", settingsTab: "behavior" }),
    ).toBe("/settings/behavior");
    expect(
      formatAppRoute({ section: "settings", mobilePrefix: "", settingsTab: "asr" }),
    ).toBe("/settings/asr");
    expect(formatAppRoute({ section: "rooms", mobilePrefix: "/m" })).toBe("/m");
    expect(formatAppRoute({ section: "rooms", mobilePrefix: "/m", roomId: "r-9" })).toBe(
      "/m/rooms/r-9",
    );
  });

  it("locks forced mobile sessions to rooms while preserving roomId and mobilePrefix", () => {
    expect(
      resolveEffectiveRoute(
        { section: "settings", mobilePrefix: "/m", settingsTab: "providers", roomId: "r-2" },
        true,
      ),
    ).toEqual({
      section: "rooms",
      mobilePrefix: "/m",
      roomId: "r-2",
    });
  });
});
