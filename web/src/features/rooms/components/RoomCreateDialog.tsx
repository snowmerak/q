import { useState } from "react";
import { FolderOpen, X } from "lucide-react";
import type { QClient } from "@/client/api";
import type { Character, Persona, RoomDetail, RoomMode } from "@/client/types";
import { DirectoryPickerDialog } from "@/components/app/DirectoryPickerDialog";
import { GLASS_PRIMARY_CLASS } from "@/components/app/glassStyles";
import { GlassButton, GlassTabs } from "@/components/liquid-glass";
import { Checkbox } from "@/components/liquid-glass/controls/Checkbox";
import {
  GlassDialog,
  GlassDialogContent,
  GlassDialogDescription,
  GlassDialogFooter,
  GlassDialogTitle,
} from "@/components/liquid-glass/glass-dialog";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import { GlassSelect } from "@/components/liquid-glass/glass-select";
import { formatCharacterName } from "@/lib/utils";

function RoomCreateForm({
  client,
  personas,
  characters,
  onClose,
  onCreated,
}: {
  client: QClient;
  personas: Persona[];
  characters: Character[];
  onClose: () => void;
  onCreated: (created: RoomDetail) => void;
}) {
  const defaultPersona = personas.find((p) => p.is_default) ?? personas[0];
  const [mode, setMode] = useState<RoomMode>("direct");
  const [title, setTitle] = useState(characters[0]?.name ?? "New Chat");
  const [personaId, setPersonaId] = useState(defaultPersona?.id ?? "");
  const [characterId, setCharacterId] = useState(characters[0]?.id ?? "");
  const [characterIds, setCharacterIds] = useState<string[]>(
    characters.slice(0, 2).map((c) => c.id),
  );
  const [maxTurns, setMaxTurns] = useState(3);
  const [workDir, setWorkDir] = useState("");
  const [dirPickerOpen, setDirPickerOpen] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState("");

  const toggleGroupCharacter = (charId: string, checked: boolean) => {
    setCharacterIds((prev) =>
      checked
        ? prev.includes(charId)
          ? prev
          : [...prev, charId]
        : prev.filter((id) => id !== charId),
    );
  };

  const handleSubmit = async () => {
    const selectedIds = mode === "group" ? characterIds : characterId ? [characterId] : [];
    if (!title.trim() || !personaId || selectedIds.length === 0) {
      setErrorMsg("Room title, persona, and at least one character are required.");
      return;
    }
    setSubmitting(true);
    setErrorMsg("");
    try {
      const created = await client.createRoom({
        title: title.trim(),
        mode,
        persona_id: personaId,
        character_ids: selectedIds,
        max_turns_per_input:
          mode === "group" ? Math.max(1, Math.min(20, maxTurns || 3)) : undefined,
        work_dir: workDir.trim() || undefined,
      });
      onCreated(created);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to create room");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <>
      <GlassDialogTitle>Create Character Room</GlassDialogTitle>
      <GlassDialogDescription>
        Bind a user persona and one or more characters for a 1:1 or group chat session.
      </GlassDialogDescription>

      <div className="min-h-0 flex-1 space-y-3 overflow-x-hidden overflow-y-auto px-0.5 pr-1.5">
        <div className="space-y-1.5">
          <span className="text-sm font-medium text-foreground">Room Mode</span>
          <GlassTabs<RoomMode>
            aria-label="Room mode"
            size="sm"
            value={mode}
            onValueChange={setMode}
            options={[
              { value: "direct", label: "Direct (1:1)" },
              { value: "group", label: "Group (Multi-Actor)" },
            ]}
            className="w-full"
          />
        </div>

        <div className="space-y-1.5">
          <label htmlFor="create-room-title" className="text-sm font-medium text-foreground">
            Room Title
          </label>
          <GlassInput
            id="create-room-title"
            size="sm"
            value={title}
            onValueChange={setTitle}
            placeholder={mode === "group" ? "Briefing Room" : "Late Night Cafe"}
            className="w-full"
          />
        </div>

        <div className="space-y-1.5">
          <label htmlFor="create-room-workdir" className="text-sm font-medium text-foreground">
            Working Directory (optional)
          </label>
          <div className="flex items-center gap-2">
            <GlassInput
              id="create-room-workdir"
              size="sm"
              value={workDir}
              onValueChange={setWorkDir}
              placeholder="Optional default folder, e.g. C:\Users\...\project or ~/notes"
              inputClassName="font-mono text-xs"
              className="w-full flex-1"
            />
            <GlassButton
              type="button"
              size="sm"
              icon={<FolderOpen aria-hidden="true" />}
              iconPosition="start"
              onClick={() => setDirPickerOpen(true)}
              className="shrink-0"
            >
              Browse
            </GlassButton>
            {workDir.trim() && (
              <GlassButton
                type="button"
                size="sm"
                className="h-8 w-8 shrink-0 px-0"
                title="Clear working directory"
                aria-label="Clear working directory"
                onClick={() => setWorkDir("")}
              >
                <X className="h-3.5 w-3.5" aria-hidden="true" />
              </GlassButton>
            )}
          </div>
        </div>

        <GlassSelect
          label="User Persona"
          value={personaId || null}
          placeholder="Select persona…"
          options={personas.map((p) => ({ value: p.id, label: p.name }))}
          onValueChange={(next) => setPersonaId(next ?? "")}
          className="w-full"
        />

        {mode === "direct" ? (
          <GlassSelect
            label="Character"
            value={characterId || null}
            placeholder="Select character…"
            options={characters.map((c) => ({ value: c.id, label: formatCharacterName(c) }))}
            onValueChange={(next) => setCharacterId(next ?? "")}
            className="w-full"
          />
        ) : (
          <>
            <div className="space-y-1.5">
              <span className="text-sm font-medium text-foreground">
                Characters ({characterIds.length} selected)
              </span>
              <div className="max-h-40 space-y-2 overflow-y-auto rounded-xl border border-border bg-background/85 p-3">
                {characters.map((c) => (
                  <Checkbox
                    key={c.id}
                    size="sm"
                    checked={characterIds.includes(c.id)}
                    onChange={(checked) => toggleGroupCharacter(c.id, checked)}
                    label={formatCharacterName(c)}
                  />
                ))}
              </div>
            </div>
            <div className="space-y-1.5">
              <label htmlFor="create-room-max-turns" className="text-sm font-medium text-foreground">
                Max Character Turns per Input
              </label>
              <GlassInput
                id="create-room-max-turns"
                size="sm"
                type="number"
                min={1}
                max={20}
                value={String(maxTurns)}
                onValueChange={(next) => setMaxTurns(Number(next) || 3)}
                className="w-full"
              />
            </div>
          </>
        )}

        {errorMsg && (
          <div className="rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
            {errorMsg}
          </div>
        )}
      </div>

      <GlassDialogFooter>
        <GlassButton type="button" disabled={submitting} onClick={onClose}>
          Cancel
        </GlassButton>
        <GlassButton
          type="button"
          material="tinted"
          disabled={
            submitting ||
            !title.trim() ||
            !personaId ||
            (mode === "direct" ? !characterId : characterIds.length === 0)
          }
          onClick={() => void handleSubmit()}
          className={GLASS_PRIMARY_CLASS}
        >
          {submitting ? "Creating…" : "Create Room"}
        </GlassButton>
      </GlassDialogFooter>

      <DirectoryPickerDialog
        open={dirPickerOpen}
        onOpenChange={setDirPickerOpen}
        client={client}
        initialPath={workDir}
        onSelect={(selectedPath) => {
          setWorkDir(selectedPath);
          setDirPickerOpen(false);
        }}
      />
    </>
  );
}

export function RoomCreateDialog({
  open,
  onOpenChange,
  client,
  personas,
  characters,
  onCreated,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  client: QClient;
  personas: Persona[];
  characters: Character[];
  onCreated: (created: RoomDetail) => void;
}) {
  return (
    <GlassDialog open={open} onOpenChange={onOpenChange}>
      <GlassDialogContent className="flex max-h-[88dvh] w-[min(34rem,calc(100%-2rem))] flex-col overflow-hidden">
        {open && (
          <RoomCreateForm
            client={client}
            personas={personas}
            characters={characters}
            onClose={() => onOpenChange(false)}
            onCreated={onCreated}
          />
        )}
      </GlassDialogContent>
    </GlassDialog>
  );
}
