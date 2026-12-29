import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { GlassButton, GlassStyles, glassTempo, setGlassTempo } from "@/components/liquid-glass";

import { popupItemGap } from "@/components/liquid-glass/glass-popup";
import { GlassSelect } from "@/components/liquid-glass/glass-select";

describe("GlassSelect", () => {
  const options = Array.from({ length: 620 }, (_, i) => ({ value: String(i), label: `Persona ${i}` }));

  it("uses a searchable input and keeps a selection near the end of a long list", () => {
    const html = renderToStaticMarkup(
      <GlassSelect label="User Persona" id="persona" options={options} value="619" />,
    );
    expect(html).toContain('id="persona"');
    expect(html).toContain('placeholder="Search…"');
    expect(html).toContain('value="Persona 619"');
    expect(html).toContain(">620</span>");
  });

  it("keeps the original popup for small lists and per-option disabled states", () => {
    for (const items of [options.slice(0, 7), [...options, { value: "x", label: "Unavailable", disabled: true }]]) {
      const html = renderToStaticMarkup(
        <GlassSelect id="policy" label="Policy" options={items} value="0" />,
      );
      expect(html).toContain('id="policy"');
      expect(html).toContain('data-slot="select-trigger"');
      expect(html).not.toContain('placeholder="Search…"');
    }
  });
});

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
