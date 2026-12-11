import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { QClient } from "@/client/api";
import { KnowledgeWorkspace } from "./KnowledgeWorkspace";

describe("Phase 4 KnowledgeWorkspace", () => {
  const client = new QClient();

  it("renders docs, search, and skills tabs without Radix dependencies", () => {
    const docsHtml = renderToStaticMarkup(
      <KnowledgeWorkspace client={client} routeTab="docs" onSelectTab={() => {}} />,
    );
    expect(docsHtml).toContain("Add Knowledge Document");
    expect(docsHtml).toContain("Add Document");

    const searchHtml = renderToStaticMarkup(
      <KnowledgeWorkspace client={client} routeTab="search" onSelectTab={() => {}} />,
    );
    expect(searchHtml).toContain("Query knowledge index");

    const skillsHtml = renderToStaticMarkup(
      <KnowledgeWorkspace client={client} routeTab="skills" onSelectTab={() => {}} />,
    );
    expect(skillsHtml).toContain("No Agent Skills found");
  });
});
