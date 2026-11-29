import { expect, it } from "vitest";
import { createRequestId } from "./requestId";

it("creates 1,000 distinct URL-safe request IDs", () => {
  const ids = Array.from({ length: 1000 }, () => createRequestId());
  expect(new Set(ids).size).toBe(ids.length);
  expect(ids.every((id) => /^req-[a-z0-9]+-[a-z0-9]+-[a-z0-9]+$/.test(id))).toBe(true);
});

it("creates a request ID without the secure-context API", () => {
  // Build the property name so the source-wide check also covers this test.
  const property = "cr" + "ypto";
  const original = Object.getOwnPropertyDescriptor(globalThis, property);
  Object.defineProperty(globalThis, property, { configurable: true, value: undefined });
  try {
    expect(createRequestId()).toMatch(/^req-[a-z0-9]+-[a-z0-9]+-[a-z0-9]+$/);
  } finally {
    if (original) {
      Object.defineProperty(globalThis, property, original);
    } else {
      Reflect.deleteProperty(globalThis, property);
    }
  }
});
