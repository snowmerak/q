import { useEffect, useState, type ChangeEvent } from "react";
import { Trash2 } from "lucide-react";
import { QAPIError, type QClient } from "@/client/api";
import type { Character, Persona, PersonaCharacterProfile } from "@/client/types";
import { GLASS_DANGER_CLASS, GLASS_PRIMARY_CLASS } from "@/components/app/glassStyles";
import { GlassActionButton, GlassButton } from "@/components/liquid-glass";
import { Switch } from "@/components/liquid-glass/controls/Switch";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import { cn, formatCharacterName } from "@/lib/utils";
import { ProfilePhotoField } from "./ProfilePhotoField";

function cleanPersonaCharacterProfile(
  profile?: PersonaCharacterProfile,
): PersonaCharacterProfile | undefined {
  const firstImpression = profile?.first_impression?.trim();
  const settings = profile?.settings?.trim();
  if (!firstImpression && !settings) return undefined;
  return { first_impression: firstImpression || undefined, settings: settings || undefined };
}

export function PersonaEditorForm({
  client,
  persona,
  characters,
  onDirtyChange,
  onSaved,
  onRequestDelete,
  onNotifyError,
}: {
  client: QClient;
  persona: Persona | null;
  characters: Character[];
  onDirtyChange?: (dirty: boolean) => void;
  onSaved: (saved: Persona) => Promise<void>;
  onRequestDelete: (persona: Persona) => void;
  onNotifyError: (message: string) => void;
}) {
  const [name, setName] = useState(persona?.name ?? "");
  const [avatarArtifactId, setAvatarArtifactId] = useState(persona?.avatar_artifact_id ?? "");
  const [uploadingAvatar, setUploadingAvatar] = useState(false);
  const [saving, setSaving] = useState(false);
  const [description, setDescription] = useState(persona?.description ?? "");
  const [isDefault, setIsDefault] = useState(persona?.is_default ?? false);
  const [charProfiles, setCharProfiles] = useState<Record<string, PersonaCharacterProfile>>(
    () => ({ ...persona?.character_profiles }),
  );
  const [selectedProfileCharId, setSelectedProfileCharId] = useState(characters[0]?.id ?? "");
  const [formError, setFormError] = useState("");

  const activeProfileCharacter =
    characters.find((character) => character.id === selectedProfileCharId) ?? characters[0];
  const activeProfileCharId = activeProfileCharacter?.id ?? "";
  const activeProfile = charProfiles[activeProfileCharId];

  const isDirty =
    name !== (persona?.name ?? "") ||
    avatarArtifactId !== (persona?.avatar_artifact_id ?? "") ||
    description !== (persona?.description ?? "") ||
    isDefault !== (persona?.is_default ?? false) ||
    JSON.stringify(charProfiles) !== JSON.stringify(persona?.character_profiles ?? {});

  useEffect(() => {
    onDirtyChange?.(isDirty);
  }, [isDirty, onDirtyChange]);

  const updateActiveProfile = (fields: PersonaCharacterProfile) => {
    if (!activeProfileCharId) return;
    setCharProfiles((profiles) => ({
      ...profiles,
      [activeProfileCharId]: { ...profiles[activeProfileCharId], ...fields },
    }));
  };

  const handleUploadPhoto = async (e: ChangeEvent<HTMLInputElement>) => {
    const input = e.target;
    const file = input.files?.[0];
    if (!file) return;
    if (!file.type.startsWith("image/") || file.type === "image/svg+xml") {
      onNotifyError("Choose an image file other than SVG.");
      input.value = "";
      return;
    }
    setUploadingAvatar(true);
    setFormError("");
    try {
      const res = await client.uploadMedia(file);
      setAvatarArtifactId(res.artifact_id);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to upload profile photo.";
      setFormError(msg);
      onNotifyError(msg);
    } finally {
      setUploadingAvatar(false);
      input.value = "";
    }
  };

  const handleSave = async () => {
    if (!name.trim()) {
      const msg = "Persona name is required.";
      setFormError(msg);
      onNotifyError(msg);
      throw new Error(msg);
    }
    setFormError("");
    const entries: [string, PersonaCharacterProfile][] = [];
    for (const [characterId, profile] of Object.entries(charProfiles)) {
      const cleaned = cleanPersonaCharacterProfile(profile);
      if (cleaned) entries.push([characterId, cleaned]);
    }
    const payload = {
      name: name.trim(),
      avatar_artifact_id: avatarArtifactId,
      description,
      is_default: isDefault,
      character_profiles: Object.fromEntries(entries),
    };

    setSaving(true);
    try {
      const saved = persona
        ? await client.patchPersona(persona.id, {
            ...payload,
            expected_version: persona.version,
          })
        : await client.createPersona(payload);
      await onSaved(saved);
    } catch (err) {
      const msg = err instanceof QAPIError ? `${err.code}: ${err.message}` : "Failed to save persona";
      setFormError(msg);
      onNotifyError(msg);
      throw err;
    } finally {
      setSaving(false);
    }
  };

  const photoControlsDisabled = uploadingAvatar || saving;
  const textareaClass =
    "flex min-h-[84px] w-full rounded-xl border border-input bg-background px-3 py-2 text-sm shadow-xs outline-none placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring";

  return (
    <div className="rounded-2xl border border-border bg-card/95 p-5 shadow-xs space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold">
            {persona ? `Edit: ${name || persona.name}` : "New User Persona"}
          </h2>
          <p className="text-sm text-muted-foreground">
            Represents your identity in conversations with characters.
          </p>
        </div>
        {persona && (
          <GlassButton
            type="button"
            size="sm"
            material="tinted"
            icon={<Trash2 aria-hidden="true" />}
            iconPosition="start"
            disabled={photoControlsDisabled}
            onClick={() => onRequestDelete(persona)}
            className={GLASS_DANGER_CLASS}
          >
            Delete
          </GlassButton>
        )}
      </div>

      {formError && (
        <div className="rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
          {formError}
        </div>
      )}

      <ProfilePhotoField
        labelName={name || "Persona"}
        avatarArtifactId={avatarArtifactId}
        savedAvatarArtifactId={persona?.avatar_artifact_id ?? ""}
        mediaUrl={(id) => client.mediaUrl(id)}
        fallbackIcon="user"
        uploading={uploadingAvatar}
        disabled={photoControlsDisabled}
        saveHint="Save to apply photo changes."
        onUploadFile={(e) => void handleUploadPhoto(e)}
        onRemove={() => setAvatarArtifactId("")}
      />

      <div className="space-y-1.5">
        <label htmlFor="p-name" className="text-sm font-medium">
          Name
        </label>
        <GlassInput
          id="p-name"
          size="sm"
          value={name}
          onValueChange={setName}
          placeholder="Alex"
          className="w-full"
        />
      </div>

      <div className="space-y-1.5">
        <label htmlFor="p-desc" className="text-sm font-medium">
          Description
        </label>
        <textarea
          id="p-desc"
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          placeholder="A late-night visitor carrying a notebook."
          className={textareaClass}
        />
      </div>

      <div className="py-1">
        <Switch
          size="sm"
          label="Default Persona"
          checked={isDefault}
          onChange={setIsDefault}
        />
      </div>

      <hr className="border-border" />

      <section className="space-y-3" aria-labelledby="p-character-profiles">
        <div className="space-y-1">
          <h3 id="p-character-profiles" className="text-sm font-medium">
            Per-Character Impressions &amp; Settings
          </h3>
          <p className="text-sm text-muted-foreground">
            When you start a new room, each character receives only their own entry.
          </p>
        </div>

        {characters.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            Create a character first to add an entry.
          </p>
        ) : (
          <div className="flex flex-wrap gap-2">
            {characters.map((character) => {
              const selected = character.id === activeProfileCharId;
              const hasProfile = Boolean(cleanPersonaCharacterProfile(charProfiles[character.id]));
              return (
                <button
                  key={character.id}
                  type="button"
                  aria-pressed={selected}
                  onClick={() => setSelectedProfileCharId(character.id)}
                  className={cn(
                    "inline-flex cursor-pointer items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium transition-colors",
                    selected
                      ? "border-primary bg-primary text-primary-foreground"
                      : "border-border bg-background text-foreground hover:bg-accent",
                  )}
                >
                  <span>{formatCharacterName(character)}</span>
                  {hasProfile && (
                    <>
                      <span className="size-1.5 rounded-full bg-current" aria-hidden="true" />
                      <span className="sr-only"> (profile defined)</span>
                    </>
                  )}
                </button>
              );
            })}
          </div>
        )}

        {activeProfileCharacter && (
          <div className="space-y-3 rounded-xl border border-border bg-background/80 p-3.5">
            <div className="flex items-center justify-between gap-2">
              <h4 className="text-sm font-medium">{activeProfileCharacter.name}</h4>
              {cleanPersonaCharacterProfile(activeProfile) && (
                <GlassButton
                  type="button"
                  size="sm"
                  onClick={() => updateActiveProfile({ first_impression: "", settings: "" })}
                >
                  Clear
                </GlassButton>
              )}
            </div>
            <div className="space-y-1.5">
              <label htmlFor="p-first-impression" className="text-sm font-medium">
                First Impression
              </label>
              <textarea
                id="p-first-impression"
                value={activeProfile?.first_impression ?? ""}
                onChange={(e) => updateActiveProfile({ first_impression: e.target.value })}
                className={textareaClass}
              />
            </div>
            <div className="space-y-1.5">
              <label htmlFor="p-character-settings" className="text-sm font-medium">
                Persona Settings
              </label>
              <textarea
                id="p-character-settings"
                value={activeProfile?.settings ?? ""}
                onChange={(e) => updateActiveProfile({ settings: e.target.value })}
                className={textareaClass}
              />
            </div>
          </div>
        )}
      </section>

      <div className="flex justify-end pt-1">
        <GlassActionButton
          material="tinted"
          disabled={photoControlsDisabled}
          pendingLabel="Saving…"
          successLabel="Saved"
          errorLabel="Retry Save"
          resetAfter={1200}
          onAction={handleSave}
          className={GLASS_PRIMARY_CLASS}
        >
          {persona ? "Save Persona" : "Create Persona"}
        </GlassActionButton>
      </div>
    </div>
  );
}
