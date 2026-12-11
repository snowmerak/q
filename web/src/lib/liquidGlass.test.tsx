import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { GlassButton, GlassStyles, glassTempo, setGlassTempo } from "@/components/liquid-glass";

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
