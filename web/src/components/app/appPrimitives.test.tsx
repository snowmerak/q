import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { ModelInfo } from "@/client/types";
import { ThemeProvider } from "@/components/theme-provider";
import { AppShell } from "./AppShell";
import { CharacterAvatar } from "./CharacterAvatar";
import { MarkdownContent } from "./MarkdownContent";
import { ModelSelect } from "./ModelSelect";
import { ReasoningSelect } from "./ReasoningSelect";
import { ThemeSwitcher } from "./ThemeSwitcher";

const MODELS: ModelInfo[] = [
  {
    id: "openai/o4-mini",
    capabilities: {
      reasoning: {
        supported: true,
        control: "effort",
        supported_efforts: ["low", "medium", "high"],
        default_effort: "medium",
      },
    },
  },
];

describe("Phase 1 app primitives", () => {
  it("renders AppShell desktop rail and hides it in mobile web mode", () => {
    const desktopHtml = renderToStaticMarkup(
      <ThemeProvider>
        <AppShell
          section="rooms"
          onSelectSection={() => {}}
          isMobileWeb={false}
          healthy={true}
        >
          <div>Workspace Body</div>
        </AppShell>
      </ThemeProvider>,
    );
    expect(desktopHtml).toContain("Workspace navigation");
    expect(desktopHtml).toContain("System Ready");
    expect(desktopHtml).toContain("Workspace Body");

    const mobileHtml = renderToStaticMarkup(
      <ThemeProvider>
        <AppShell
          section="rooms"
          onSelectSection={() => {}}
          isMobileWeb={true}
          healthy={false}
        >
          <div>Mobile Body</div>
        </AppShell>
      </ThemeProvider>,
    );
    expect(mobileHtml).not.toContain("Workspace navigation");
    expect(mobileHtml).toContain("Mobile Body");
  });

  it("renders ThemeSwitcher and CharacterAvatar fallback cleanly", () => {
    const html = renderToStaticMarkup(
      <ThemeProvider>
        <ThemeSwitcher />
        <CharacterAvatar name="Jian" />
      </ThemeProvider>,
    );
    expect(html).toContain("Theme: system");
    expect(html).toContain("data-glass-host");
  });

  it("renders MarkdownContent safely with tone variants", () => {
    const html = renderToStaticMarkup(
      <MarkdownContent content={"**Hello**\n\n[Docs](https://example.com)"} tone="inverted" />,
    );
    expect(html).toContain("<strong>Hello</strong>");
    expect(html).toContain('target="_blank"');
    expect(html).toContain("text-primary-foreground");
  });

  it("renders ModelSelect and ReasoningSelect using Liquid Glass controls", () => {
    const modelHtml = renderToStaticMarkup(
      <ModelSelect
        value="openai/o4-mini"
        onChange={() => {}}
        options={[{ id: "openai/o4-mini", label: "o4-mini" }]}
      />,
    );
    expect(modelHtml).toContain("data-glass-host");

    const reasoningHtml = renderToStaticMarkup(
      <ReasoningSelect
        modelId="openai/o4-mini"
        models={MODELS}
        value="high"
        onChange={() => {}}
      />,
    );
    expect(reasoningHtml).toContain("Default effort: medium");
  });

  it("keeps search inside the picker for long model lists and counts unique choices", () => {
    const manyModels = Array.from({ length: 620 }, (_, idx) => ({
      id: `openai/model-${idx}`,
      label: `openai/model-${idx} · ctx 256000`,
    }));
    const html = renderToStaticMarkup(
      <ModelSelect
        label="Chat Model Override"
        value="openai/model-0"
        onChange={() => {}}
        options={[...manyModels, manyModels[0], { id: "" }]}
      />,
    );
    expect(html).toContain("Chat Model Override");
    expect(html).toContain('role="combobox"');
    expect(html).toContain('placeholder="Search provider or model…"');
    expect(html).not.toContain("Filter models…");
    expect(html).toContain(">620</span>");
    expect(html).toContain('value="openai/model-0 · ctx 256000"');
    expect(html).not.toContain("256000 (openai/model-0)");
  });
});
