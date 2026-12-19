import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { GlassButton, GlassStyles, glassTempo, setGlassTempo } from "@/components/liquid-glass";

import { popupItemGap } from "@/components/liquid-glass/glass-popup";

it("keeps the stagger for short menus without delaying scroll for long model lists", () => {
  expect(popupItemGap(7)).toBeGreaterThan(0);
  expect(popupItemGap(8)).toBe(0);
  expect(popupItemGap(610)).toBe(0);
});

describe("Liquid Glass Phase 0 setup", () => {
  it("sets and reads the default glass tempo", () => {
    setGlassTempo("default");
    expect(glassTempo()).toBe("default");
  });

  it("renders GlassStyles and GlassButton fallback markup without WebGL2", () => {
    const stylesHtml = renderToStaticMarkup(<GlassStyles />);
    expect(stylesHtml).toContain("<style");
    expect(stylesHtml).toContain("data-glass-host");

    const buttonHtml = renderToStaticMarkup(<GlassButton>Action</GlassButton>);
    expect(buttonHtml).toContain("data-glass-host");
    expect(buttonHtml).toContain("Action");
  });
});
