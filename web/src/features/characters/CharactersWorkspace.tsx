import { useState } from "react";
import { Plus } from "lucide-react";
import type { QClient } from "@/client/api";
import type { Character, Persona } from "@/client/types";
import { CharacterAvatar } from "@/components/app/CharacterAvatar";
import { GLASS_DANGER_CLASS, GLASS_PRIMARY_CLASS } from "@/components/app/glassStyles";
import { GlassButton, GlassTabs } from "@/components/liquid-glass";
import {
  GlassDialog,
  GlassDialogContent,
  GlassDialogDescription,
  GlassDialogFooter,
  GlassDialogTitle,
} from "@/components/liquid-glass/glass-dialog";
import { toast } from "@/components/liquid-glass/glass-toast";
import type { CharacterTab } from "@/lib/route";
import { cn, formatCharacterName } from "@/lib/utils";
import { CharacterEditorForm } from "./components/CharacterEditorForm";
import { DeleteEntityDialog } from "./components/DeleteEntityDialog";
import { PersonaEditorForm } from "./components/PersonaEditorForm";
import { useCharactersData } from "./hooks/useCharactersData";

export function CharactersWorkspace({
  client,
  routeTab = "characters",
  routeEntityId,
  onNavigate,
}: {
  client: QClient;
  routeTab?: CharacterTab;
  routeEntityId?: string;
  onNavigate: (tab: CharacterTab, entityId?: string, opts?: { replace?: boolean }) => void;
}) {
  const {
    characters,
    personas,
    models,
    providers,
    defaultRoles,
    decisionModels,
    toolCatalog,
    toolCatalogFailed,
    error,
    refreshAll,
    clearError,
  } = useCharactersData(client);

  const [isDirty, setIsDirty] = useState(false);
  const [pendingNav, setPendingNav] = useState<{ tab: CharacterTab; entityId?: string } | null>(
    null,
  );
  const [deleteTarget, setDeleteTarget] = useState<
    | { kind: "character"; item: Character }
    | { kind: "persona"; item: Persona }
    | null
  >(null);

  const selectedChar =
    routeTab === "characters" && routeEntityId
      ? (characters.find((c) => c.id === routeEntityId) ?? null)
      : null;
  const selectedPersona =
    routeTab === "personas" && routeEntityId
      ? (personas.find((p) => p.id === routeEntityId) ?? null)
      : null;

  const requestNavigate = (tab: CharacterTab, entityId?: string) => {
    if (tab === routeTab && entityId === routeEntityId) return;
    if (isDirty) {
      setPendingNav({ tab, entityId });
      return;
    }
    onNavigate(tab, entityId);
  };

  const confirmDiscard = () => {
    if (!pendingNav) return;
    const target = pendingNav;
    setPendingNav(null);
    setIsDirty(false);
    onNavigate(target.tab, target.entityId);
  };

  const getMediaUrl = (id: string) => client.mediaUrl(id);

  return (
    <div className="flex-1 overflow-auto p-6">
      <div className="mx-auto max-w-5xl space-y-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-xl font-semibold tracking-tight">Characters &amp; Personas</h1>
            <p className="text-sm text-muted-foreground">
              Author character personalities, initial values, model preferences, and your user
              personas.
            </p>
          </div>
          <GlassTabs<CharacterTab>
            aria-label="Characters and personas"
            size="sm"
            value={routeTab}
            onValueChange={(nextTab) => requestNavigate(nextTab)}
            options={[
              { value: "characters", label: `Characters (${characters.length})` },
              { value: "personas", label: `User Personas (${personas.length})` },
            ]}
          />
        </div>

        {error && (
          <div className="flex items-center justify-between gap-2 rounded-xl border border-destructive/40 bg-destructive/10 px-4 py-2.5 text-xs text-destructive">
            <span>{error}</span>
            <button type="button" className="underline cursor-pointer" onClick={clearError}>
              Dismiss
            </button>
          </div>
        )}

        {routeTab === "characters" ? (
          <div className="grid grid-cols-1 gap-5 md:grid-cols-[248px_1fr]">
            <div className="h-fit rounded-2xl border border-border bg-card/90 p-2.5 shadow-xs space-y-2">
              <GlassButton
                type="button"
                size="sm"
                material="tinted"
                icon={<Plus aria-hidden="true" />}
                iconPosition="start"
                onClick={() => requestNavigate("characters")}
                className={`w-full ${GLASS_PRIMARY_CLASS}`}
              >
                New Character
              </GlassButton>
              <div className="max-h-[480px] space-y-1 overflow-y-auto pr-0.5">
                {characters.map((c) => {
                  const selected = selectedChar?.id === c.id;
                  return (
                    <button
                      key={c.id}
                      type="button"
                      onClick={() => requestNavigate("characters", c.id)}
                      className={cn(
                        "flex w-full cursor-pointer items-center gap-2 rounded-xl px-3 py-2 text-left text-sm transition-colors",
                        selected
                          ? "bg-primary/12 font-medium text-foreground ring-1 ring-primary/25"
                          : "text-muted-foreground hover:bg-accent hover:text-foreground",
                      )}
                    >
                      <CharacterAvatar
                        name={c.name}
                        avatarArtifactId={c.avatar_artifact_id}
                        mediaUrl={getMediaUrl}
                        size="sm"
                      />
                      <div className="min-w-0 flex-1">
                        <div className="truncate">{formatCharacterName(c)}</div>
                        <div className="text-[11px] text-muted-foreground">v{c.version}</div>
                      </div>
                    </button>
                  );
                })}
              </div>
            </div>

            <CharacterEditorForm
              key={`${selectedChar?.id ?? "__new__"}:${selectedChar?.version ?? 0}`}
              client={client}
              character={selectedChar}
              models={models}
              providers={providers}
              defaultRoles={defaultRoles}
              decisionModels={decisionModels}
              toolCatalog={toolCatalog}
              toolCatalogFailed={toolCatalogFailed}
              onDirtyChange={setIsDirty}
              onSaved={async (saved) => {
                setIsDirty(false);
                await refreshAll();
                onNavigate("characters", saved.id, { replace: true });
                toast.success(`Saved character "${saved.name}"`);
              }}
              onRequestDelete={(char) => setDeleteTarget({ kind: "character", item: char })}
              onNotifyError={(msg) => toast.error(msg)}
            />
          </div>
        ) : (
          <div className="grid grid-cols-1 gap-5 md:grid-cols-[248px_1fr]">
            <div className="h-fit rounded-2xl border border-border bg-card/90 p-2.5 shadow-xs space-y-2">
              <GlassButton
                type="button"
                size="sm"
                material="tinted"
                icon={<Plus aria-hidden="true" />}
                iconPosition="start"
                onClick={() => requestNavigate("personas")}
                className={`w-full ${GLASS_PRIMARY_CLASS}`}
              >
                New Persona
              </GlassButton>
              <div className="max-h-[480px] space-y-1 overflow-y-auto pr-0.5">
                {personas.map((p) => {
                  const selected = selectedPersona?.id === p.id;
                  return (
                    <button
                      key={p.id}
                      type="button"
                      onClick={() => requestNavigate("personas", p.id)}
                      className={cn(
                        "flex w-full cursor-pointer items-center gap-2 rounded-xl px-3 py-2 text-left text-sm transition-colors",
                        selected
                          ? "bg-primary/12 font-medium text-foreground ring-1 ring-primary/25"
                          : "text-muted-foreground hover:bg-accent hover:text-foreground",
                      )}
                    >
                      <CharacterAvatar
                        name={p.name}
                        avatarArtifactId={p.avatar_artifact_id}
                        mediaUrl={getMediaUrl}
                        fallbackIcon="user"
                        size="sm"
                      />
                      <div className="flex min-w-0 flex-1 items-center justify-between gap-2">
                        <span className="truncate">{p.name}</span>
                        {p.is_default && (
                          <span className="inline-flex shrink-0 items-center rounded-full bg-secondary px-2 py-0.5 text-[10px] font-medium text-secondary-foreground">
                            default
                          </span>
                        )}
                      </div>
                    </button>
                  );
                })}
              </div>
            </div>

            <PersonaEditorForm
              key={`${selectedPersona?.id ?? "__new__"}:${selectedPersona?.version ?? 0}`}
              client={client}
              persona={selectedPersona}
              characters={characters}
              onDirtyChange={setIsDirty}
              onSaved={async (saved) => {
                setIsDirty(false);
                await refreshAll();
                onNavigate("personas", saved.id, { replace: true });
                toast.success(`Saved persona "${saved.name}"`);
              }}
              onRequestDelete={(p) => setDeleteTarget({ kind: "persona", item: p })}
              onNotifyError={(msg) => toast.error(msg)}
            />
          </div>
        )}
      </div>

      <GlassDialog alert open={Boolean(pendingNav)} onOpenChange={(o) => !o && setPendingNav(null)}>
        <GlassDialogContent>
          <GlassDialogTitle>Discard unsaved changes?</GlassDialogTitle>
          <GlassDialogDescription>
            You have unsaved edits in the current form. Switching now will discard them.
          </GlassDialogDescription>
          <GlassDialogFooter>
            <GlassButton type="button" onClick={() => setPendingNav(null)}>
              Keep Editing
            </GlassButton>
            <GlassButton
              type="button"
              material="tinted"
              onClick={confirmDiscard}
              className={GLASS_DANGER_CLASS}
            >
              Discard Changes
            </GlassButton>
          </GlassDialogFooter>
        </GlassDialogContent>
      </GlassDialog>

      <DeleteEntityDialog
        open={Boolean(deleteTarget)}
        title={deleteTarget?.kind === "persona" ? "Delete Persona" : "Delete Character"}
        description={
          deleteTarget
            ? `Delete “${deleteTarget.item.name}”? Existing room snapshots remain intact, but this profile cannot be recovered.`
            : ""
        }
        slideLabel={
          deleteTarget?.kind === "persona"
            ? "Slide to delete persona"
            : "Slide to delete character"
        }
        onClose={() => setDeleteTarget(null)}
        onConfirm={async () => {
          if (!deleteTarget) return;
          if (deleteTarget.kind === "character") {
            await client.deleteCharacter(deleteTarget.item.id);
            setIsDirty(false);
            setDeleteTarget(null);
            await refreshAll();
            onNavigate("characters", undefined, { replace: true });
            toast.success("Character deleted");
          } else {
            await client.deletePersona(deleteTarget.item.id);
            setIsDirty(false);
            setDeleteTarget(null);
            await refreshAll();
            onNavigate("personas", undefined, { replace: true });
            toast.success("Persona deleted");
          }
        }}
      />
    </div>
  );
}
