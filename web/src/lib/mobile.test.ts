import { describe, expect, it } from "vitest";
import { computeVisualViewportStyle, isMobileRoutePath, isMobileUIModeValue } from "./mobile";

describe("isMobileRoutePath", () => {
  it("matches explicit mobile routes", () => {
    expect(isMobileRoutePath("/m")).toBe(true);
    expect(isMobileRoutePath("/m/")).toBe(true);
    expect(isMobileRoutePath("/m/rooms")).toBe(true);
    expect(isMobileRoutePath("/mobile")).toBe(true);
    expect(isMobileRoutePath("/mobile/123")).toBe(true);
    expect(isMobileRoutePath(" /Mobile/Rooms ")).toBe(true);
  });

  it("does not match desktop or unrelated prefixes", () => {
    expect(isMobileRoutePath("/")).toBe(false);
    expect(isMobileRoutePath("/messages")).toBe(false);
    expect(isMobileRoutePath("/models")).toBe(false);
    expect(isMobileRoutePath("/mobiles")).toBe(false);
  });
});

describe("isMobileUIModeValue", () => {
  it("recognizes mobile meta content case-insensitively", () => {
    expect(isMobileUIModeValue("mobile")).toBe(true);
    expect(isMobileUIModeValue(" Mobile ")).toBe(true);
    expect(isMobileUIModeValue("desktop")).toBe(false);
    expect(isMobileUIModeValue(null)).toBe(false);
    expect(isMobileUIModeValue(undefined)).toBe(false);
  });
});

describe("computeVisualViewportStyle", () => {
  it("returns rounded height and clamped offsetTop", () => {
    expect(computeVisualViewportStyle(742.6, 12.4)).toEqual({
      top: "12px",
      height: "743px",
    });
    expect(computeVisualViewportStyle(600, -18)).toEqual({
      top: "0px",
      height: "600px",
    });
  });

  it("returns undefined for non-positive or non-finite height", () => {
    expect(computeVisualViewportStyle(0, 0)).toBeUndefined();
    expect(computeVisualViewportStyle(-10, 0)).toBeUndefined();
    expect(computeVisualViewportStyle(Number.NaN, 0)).toBeUndefined();
  });
});
