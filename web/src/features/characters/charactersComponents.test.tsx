import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { QClient } from "@/client/api";
import type { Character, Persona } from "@/client/types";
import { CharacterEditorForm } from "./components/CharacterEditorForm";
import { DeleteEntityDialog } from "./components/DeleteEntityDialog";
import { PersonaEditorForm } from "./components/PersonaEditorForm";

const sampleCharacter: Character = {
  id: "c1",
  name: "Ari",
  role: "Research",
  personality: "Curious",
  version: 2,
  created_at: 0,
  updated_at: 0,
};

const samplePersona: Persona = {
  id: "p1",
  name: "Alex",
  is_default: true,
  version: 1,
  created_at: 0,
  updated_at: 0,
};

describe("Phase 3 Characters Liquid Glass components", () => {
  const client = new QClient();

  it("renders CharacterEditorForm and PersonaEditorForm cleanly", () => {
    const charHtml = renderToStaticMarkup(
      <CharacterEditorForm
        client={client}
        character={sampleCharacter}
        models={[]}
        providers={[]}
        defaultRoles={{}}
        decisionModels={[]}
        toolCatalogFailed={false}
        onSaved={async () => {}}
        onRequestDelete={() => {}}
        onNotifyError={() => {}}
      />,
    );
    expect(charHtml).toContain("Edit: Ari");
    expect(charHtml).toContain("Save Changes");
    expect(charHtml).toContain("data-glass-host");

    const personaHtml = renderToStaticMarkup(
      <PersonaEditorForm
        client={client}
        persona={samplePersona}
        characters={[sampleCharacter]}
        onSaved={async () => {}}
        onRequestDelete={() => {}}
        onNotifyError={() => {}}
      />,
    );
    expect(personaHtml).toContain("Edit: Alex");
    expect(personaHtml).toContain("Default Persona");
    expect(personaHtml).toContain("Save Persona");
  });

  it("renders closed DeleteEntityDialog cleanly", () => {
    const html = renderToStaticMarkup(
      <DeleteEntityDialog
        open={false}
        title="Delete Character"
        description="Delete Ari?"
        slideLabel="Slide to delete character"
        onClose={() => {}}
        onConfirm={async () => {}}
      />,
    );
    expect(html).toBe("");
  });
});
