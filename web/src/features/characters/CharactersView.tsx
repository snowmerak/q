import { useCallback, useEffect, useRef, useState, type ChangeEvent } from "react";
import { Plus, Save, Trash2 } from "lucide-react";
import type { QClient } from "@/client/api";
import { QAPIError } from "@/client/api";
import type {
  ApprovalMode,
  Character,
  CharacterToolAccess,
  DecisionModelInfo,
  LLMRolesConfig,
  ModelInfo,
  Persona,
  PersonaCharacterProfile,
  ProviderSummary,
  ToolSummary,
} from "@/client/types";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { CharacterAvatar } from "@/components/ui/character-avatar";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ModelSelect } from "@/components/ui/model-select";
import {
  findDiscoveredModel,
  ReasoningSelect,
  reconcileReasoningEffort,
} from "@/components/ui/reasoning-select";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Separator } from "@/components/ui/separator";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { cn, formatCharacterName } from "@/lib/utils";
import {
  acpModeOptions,
  chatModelForProvider,
  filterModelsByProvider,
  findProviderForModel,
  isACPModel,
} from "./acpHelpers";

function cleanPersonaCharacterProfile(
  profile?: PersonaCharacterProfile,
): PersonaCharacterProfile | undefined {
  const firstImpression = profile?.first_impression?.trim();
  const settings = profile?.settings?.trim();
  if (!firstImpression && !settings) return undefined;
  return { first_impression: firstImpression || undefined, settings: settings || undefined };
}

function ProfilePhotoField({
  labelName,
  avatarArtifactId,
  savedAvatarArtifactId,
  mediaUrl,
  fallbackIcon,
  uploading,
  disabled,
  saveHint,
  onUploadFile,
  onRemove,
}: {
  labelName: string;
  avatarArtifactId: string;
  savedAvatarArtifactId: string;
  mediaUrl: (artifactId: string) => string;
  fallbackIcon: "bot" | "user";
  uploading: boolean;
  disabled: boolean;
  saveHint: string;
  onUploadFile: (e: ChangeEvent<HTMLInputElement>) => void;
  onRemove: () => void;
}) {
  const inputRef = useRef<HTMLInputElement | null>(null);
  return (
    <div className="space-y-1.5">
      <div className="text-sm font-medium">Profile Photo</div>
      <div className="flex items-center gap-3">
        <CharacterAvatar
          name={labelName}
          avatarArtifactId={avatarArtifactId}
          mediaUrl={mediaUrl}
          fallbackIcon={fallbackIcon}
          size="lg"
        />
        <div className="space-y-1.5">
          <input
            ref={inputRef}
            type="file"
            accept="image/png,image/jpeg,image/webp,image/gif"
            hidden
            onChange={onUploadFile}
          />
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={disabled}
              onClick={() => inputRef.current?.click()}
            >
              {uploading
                ? "Uploading…"
                : avatarArtifactId
                  ? "Change Photo"
                  : "Upload Photo"}
            </Button>
            {avatarArtifactId && (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={disabled}
                onClick={onRemove}
              >
                Remove
              </Button>
            )}
          </div>
          {avatarArtifactId !== savedAvatarArtifactId && (
            <p className="text-xs text-muted-foreground">{saveHint}</p>
          )}
        </div>
      </div>
    </div>
  );
}

export function CharactersView({ client }: { client: QClient }) {
  const [characters, setCharacters] = useState<Character[]>([]);
  const [personas, setPersonas] = useState<Persona[]>([]);
  const [models, setModels] = useState<ModelInfo[]>([]);
  const [providers, setProviders] = useState<ProviderSummary[]>([]);
  const [defaultRoles, setDefaultRoles] = useState<LLMRolesConfig>({});
  const [decisionModels, setDecisionModels] = useState<DecisionModelInfo[]>([]);
  const [selectedCharId, setSelectedCharId] = useState<string>("__new__");
  const [selectedPersonaId, setSelectedPersonaId] = useState<string>("__new__");
  const [banner, setBanner] = useState<string>("");

  // Character form
  const [charName, setCharName] = useState("");
  const [charRole, setCharRole] = useState("");
  const [charAvatarArtifactId, setCharAvatarArtifactId] = useState("");
  const [uploadingAvatar, setUploadingAvatar] = useState(false);
  const [savingCharacter, setSavingCharacter] = useState(false);
  const characterSelection = useRef(0);
  const [personality, setPersonality] = useState("");
  const [background, setBackground] = useState("");
  const [appearance, setAppearance] = useState("");
  const [initialValuesText, setInitialValuesText] = useState("");
  const [initialLongGoalsText, setInitialLongGoalsText] = useState("");
  const [initialMediumGoalsText, setInitialMediumGoalsText] = useState("");
  const [chatModel, setChatModel] = useState("");
  const [chatProviderFilter, setChatProviderFilter] = useState("");
  const [chatProviderFilterEdited, setChatProviderFilterEdited] = useState(false);
  const [reasoningEffort, setReasoningEffort] = useState("");
  const [acpMode, setACPMode] = useState("");
  const [memoryModel, setMemoryModel] = useState("");
  const [memoryReasoningEffort, setMemoryReasoningEffort] = useState("");
  const [recallPlannerModel, setRecallPlannerModel] = useState("");
  const [decisionModel, setDecisionModel] = useState("");
  const [approvalOverride, setApprovalOverride] = useState<"" | ApprovalMode>("");
  const [toolAccessMode, setToolAccessMode] = useState<CharacterToolAccess["mode"]>("all");
  const [selectedTools, setSelectedTools] = useState<string[]>([]);
  const [toolCatalog, setToolCatalog] = useState<ToolSummary[]>();
  const [toolCatalogFailed, setToolCatalogFailed] = useState(false);
  const [charVersion, setCharVersion] = useState<number>(1);

  // Persona form
  const [personaName, setPersonaName] = useState("");
  const [personaAvatarArtifactId, setPersonaAvatarArtifactId] = useState("");
  const [uploadingPersonaAvatar, setUploadingPersonaAvatar] = useState(false);
  const [savingPersona, setSavingPersona] = useState(false);
  const personaSelection = useRef(0);
  const [personaDesc, setPersonaDesc] = useState("");
  const [personaDefault, setPersonaDefault] = useState(false);
  const [personaVersion, setPersonaVersion] = useState<number>(1);
  const [personaCharProfiles, setPersonaCharProfiles] = useState<
    Record<string, PersonaCharacterProfile>
  >({});
  const [selectedProfileCharId, setSelectedProfileCharId] = useState("");

  const effectiveChatModel = chatModel || defaultRoles.chat_model || "";
  const chatACP = findDiscoveredModel(effectiveChatModel, models)?.capabilities?.acp;
  const enabledProviders = providers.filter((provider) => provider.enabled);
  // The selected character's model can identify its provider as soon as the catalog arrives.
  const chatProvider = chatProviderFilterEdited
    ? enabledProviders.find((provider) => provider.prefix === chatProviderFilter)
    : findProviderForModel(chatModel, enabledProviders);
  const activeChatProviderFilter = chatProvider?.prefix ?? "";

  const activeProfileCharacter =
    characters.find((character) => character.id === selectedProfileCharId) ?? characters[0];
  const activeProfileCharId = activeProfileCharacter?.id ?? "";
  const activeProfile = personaCharProfiles[activeProfileCharId];

  const updateActiveProfile = (fields: PersonaCharacterProfile) => {
    setPersonaCharProfiles((profiles) => ({
      ...profiles,
      [activeProfileCharId]: { ...profiles[activeProfileCharId], ...fields },
    }));
  };

  const loadAll = useCallback(async () => {
    try {
      const [cRes, pRes, mRes, dRes] = await Promise.all([
        client.listCharacters(),
        client.listPersonas(),
        client.listModels(),
        client.listDecisionModels(),
      ]);
      setCharacters(cRes.items);
      setPersonas(pRes.items);
      setModels(mRes.models);
      setProviders(mRes.providers ?? []);
      setDefaultRoles(mRes.default_roles ?? {});
      setDecisionModels(dRes.models);
    } catch (err) {
      setBanner(err instanceof Error ? err.message : "Failed to load catalog");
    }
  }, [client]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  useEffect(() => {
    let active = true;
    setToolCatalogFailed(false);
    void client.listTools().then(
      ({ items }) => {
        if (active) setToolCatalog(items);
      },
      () => {
        if (active) setToolCatalogFailed(true);
      },
    );
    return () => {
      active = false;
    };
  }, [client]);

  const unavailableTools = selectedTools.filter(
    (name) => !toolCatalog?.some((tool) => tool.name === name),
  );

  const toggleTool = (name: string, checked: boolean) => {
    setSelectedTools((tools) => checked ? [...tools, name] : tools.filter((tool) => tool !== name));
  };

  const selectCharacter = (c: Character | null) => {
    characterSelection.current++;
    setBanner("");
    setCharAvatarArtifactId(c?.avatar_artifact_id ?? "");
    setChatModel(c?.model_prefs?.chat_model ?? "");
    setChatProviderFilter("");
    setChatProviderFilterEdited(false);
    setACPMode(c?.model_prefs?.acp_mode ?? "");
    setToolAccessMode(c?.tool_access?.mode ?? "all");
    setSelectedTools(c?.tool_access?.mode === "selected" ? c.tool_access.tools ?? [] : []);
    setCharRole(c?.role ?? "");
    if (!c) {
      setSelectedCharId("__new__");
      setCharName("");
      setPersonality("");
      setBackground("");
      setAppearance("");
      setInitialValuesText("");
      setInitialLongGoalsText("");
      setInitialMediumGoalsText("");
      setReasoningEffort("");
      setMemoryModel("");
      setMemoryReasoningEffort("");
      setRecallPlannerModel("");
      setDecisionModel("");
      setApprovalOverride("");
      setCharVersion(1);
      return;
    }
    setSelectedCharId(c.id);
    setCharName(c.name);
    setPersonality(c.personality ?? "");
    setBackground(c.background ?? "");
    setAppearance(c.appearance ?? "");
    setInitialValuesText((c.initial_values ?? []).join("\n"));
    setInitialLongGoalsText((c.initial_goals?.long ?? []).join("\n"));
    setInitialMediumGoalsText((c.initial_goals?.medium ?? []).join("\n"));
    setReasoningEffort(c.model_prefs?.reasoning_effort ?? "");
    setMemoryModel(c.model_prefs?.memory_model ?? "");
    setMemoryReasoningEffort(c.model_prefs?.memory_reasoning_effort ?? "");
    setRecallPlannerModel(c.model_prefs?.recall_planner_model ?? "");
    setDecisionModel(c.model_prefs?.decision_model ?? "");
    setApprovalOverride(c.approval_policy_override ?? "");
    setCharVersion(c.version);
  };

  const changeChatModel = (modelId: string) => {
    setChatModel(modelId);
    const nextEffectiveChatModel = modelId || defaultRoles.chat_model || "";
    setReasoningEffort((cur) => reconcileReasoningEffort(nextEffectiveChatModel, cur, models));
    if (!isACPModel(nextEffectiveChatModel, models, providers)) setACPMode("");
    if (!memoryModel) {
      const nextEffectiveMemoryModel = defaultRoles.memory_model || nextEffectiveChatModel;
      setMemoryReasoningEffort((cur) => reconcileReasoningEffort(nextEffectiveMemoryModel, cur, models));
    }
  };

  const selectPersona = (p: Persona | null) => {
    personaSelection.current++;
    setBanner("");
    setPersonaAvatarArtifactId(p?.avatar_artifact_id ?? "");
    setPersonaCharProfiles({ ...p?.character_profiles });
    setSelectedProfileCharId(characters[0]?.id ?? "");
    if (!p) {
      setSelectedPersonaId("__new__");
      setPersonaName("");
      setPersonaDesc("");
      setPersonaDefault(false);
      setPersonaVersion(1);
      return;
    }
    setSelectedPersonaId(p.id);
    setPersonaName(p.name);
    setPersonaDesc(p.description ?? "");
    setPersonaDefault(p.is_default);
    setPersonaVersion(p.version);
  };

  const uploadAvatarPhoto = async (
    e: ChangeEvent<HTMLInputElement>,
    selectionRef: { current: number },
    setUploading: (busy: boolean) => void,
    setArtifactId: (id: string) => void,
    entityLabel: string,
  ) => {
    const input = e.target;
    const file = input.files?.[0];
    if (!file) return;
    if (!file.type.startsWith("image/") || file.type === "image/svg+xml") {
      setBanner("Choose an image file other than SVG.");
      input.value = "";
      return;
    }

    const selection = selectionRef.current;
    setUploading(true);
    setBanner("");
    try {
      const res = await client.uploadMedia(file);
      if (selectionRef.current === selection) {
        setArtifactId(res.artifact_id);
        setBanner(`Profile photo uploaded. Save ${entityLabel} to apply.`);
      }
    } catch (err) {
      if (selectionRef.current === selection) {
        setBanner(err instanceof Error ? err.message : "Failed to upload profile photo.");
      }
    } finally {
      setUploading(false);
      input.value = "";
    }
  };

  const saveCharacter = async () => {
    if (!charName.trim()) {
      setBanner("Character name is required.");
      return;
    }
    setBanner("");
    const values = initialValuesText
      .split("\n")
      .map((s) => s.trim())
      .filter(Boolean);
    const long = initialLongGoalsText
      .split("\n")
      .map((goal) => goal.trim())
      .filter(Boolean)
      .slice(0, 6);
    const medium = initialMediumGoalsText
      .split("\n")
      .map((goal) => goal.trim())
      .filter(Boolean)
      .slice(0, 8);
    const hasPrefs =
      chatModel ||
      reasoningEffort ||
      acpMode ||
      memoryModel ||
      memoryReasoningEffort ||
      recallPlannerModel ||
      decisionModel;
    const builtPrefs = {
      ...(chatModel ? { chat_model: chatModel } : {}),
      ...(reasoningEffort ? { reasoning_effort: reasoningEffort } : {}),
      ...(acpMode ? { acp_mode: acpMode } : {}),
      ...(memoryModel ? { memory_model: memoryModel } : {}),
      ...(memoryReasoningEffort ? { memory_reasoning_effort: memoryReasoningEffort } : {}),
      ...(recallPlannerModel ? { recall_planner_model: recallPlannerModel } : {}),
      ...(decisionModel ? { decision_model: decisionModel } : {}),
    };
    const toolAccess: CharacterToolAccess = toolAccessMode === "all"
      ? { mode: "all" }
      : { mode: "selected", tools: selectedTools };
    const payload = {
      name: charName.trim(),
      role: charRole.trim(),
      avatar_artifact_id: charAvatarArtifactId,
      personality,
      background,
      appearance,
      initial_values: values,
      initial_goals: { long, medium },
      model_prefs: hasPrefs
        ? builtPrefs
        : selectedCharId === "__new__"
          ? undefined
          : {},
      ...(approvalOverride ? { approval_policy_override: approvalOverride } : {}),
      tool_access: toolAccess,
    };
    setSavingCharacter(true);
    try {
      if (selectedCharId === "__new__") {
        const created = await client.createCharacter(payload);
        await loadAll();
        selectCharacter(created);
      } else {
        const updated = await client.patchCharacter(selectedCharId, {
          ...payload,
          expected_version: charVersion,
        });
        await loadAll();
        selectCharacter(updated);
      }
      setBanner("Saved character.");
    } catch (err) {
      setBanner(err instanceof QAPIError ? `${err.code}: ${err.message}` : "Failed to save character");
    } finally {
      setSavingCharacter(false);
    }
  };

  const deleteCharacter = async () => {
    if (selectedCharId === "__new__") return;
    try {
      await client.deleteCharacter(selectedCharId);
      await loadAll();
      selectCharacter(null);
    } catch (err) {
      setBanner(err instanceof Error ? err.message : "Failed to delete character");
    }
  };

  const savePersona = async () => {
    if (!personaName.trim()) {
      setBanner("Persona name is required.");
      return;
    }
    setBanner("");
    const entries: [string, PersonaCharacterProfile][] = [];
    for (const [characterId, profile] of Object.entries(personaCharProfiles)) {
      const cleaned = cleanPersonaCharacterProfile(profile);
      if (cleaned) entries.push([characterId, cleaned]);
    }
    const cleanedProfiles = Object.fromEntries(entries);
    const payload = {
      name: personaName.trim(),
      avatar_artifact_id: personaAvatarArtifactId,
      description: personaDesc,
      is_default: personaDefault,
      character_profiles: cleanedProfiles,
    };
    setSavingPersona(true);
    try {
      if (selectedPersonaId === "__new__") {
        const created = await client.createPersona(payload);
        await loadAll();
        selectPersona(created);
      } else {
        const updated = await client.patchPersona(selectedPersonaId, {
          ...payload,
          expected_version: personaVersion,
        });
        await loadAll();
        selectPersona(updated);
      }
      setBanner("Saved persona.");
    } catch (err) {
      setBanner(err instanceof QAPIError ? `${err.code}: ${err.message}` : "Failed to save persona");
    } finally {
      setSavingPersona(false);
    }
  };

  const deletePersona = async () => {
    if (selectedPersonaId === "__new__") return;
    try {
      await client.deletePersona(selectedPersonaId);
      await loadAll();
      selectPersona(null);
    } catch (err) {
      setBanner(err instanceof Error ? err.message : "Failed to delete persona");
    }
  };

  const selectedChar = characters.find((character) => character.id === selectedCharId);
  const selectedPersona = personas.find((persona) => persona.id === selectedPersonaId);
  const getMediaUrl = (id: string) => client.mediaUrl(id);
  const photoControlsDisabled = uploadingAvatar || savingCharacter;
  const personaPhotoControlsDisabled = uploadingPersonaAvatar || savingPersona;

  return (
    <div className="flex-1 overflow-auto p-6">
      <div className="mx-auto max-w-5xl space-y-4">
        <div className="flex items-center justify-between">
          <div>
            <h1 className="text-xl font-semibold tracking-tight">Characters &amp; Personas</h1>
            <p className="text-sm text-muted-foreground">
              Author character personalities, initial values, model preferences, and your user personas.
            </p>
          </div>
          {banner && <Badge variant="outline">{banner}</Badge>}
        </div>

        <Tabs defaultValue="characters">
          <TabsList>
            <TabsTrigger value="characters">Characters ({characters.length})</TabsTrigger>
            <TabsTrigger value="personas">User Personas ({personas.length})</TabsTrigger>
          </TabsList>

          <TabsContent value="characters">
            <div className="grid grid-cols-1 gap-5 md:grid-cols-[240px_1fr]">
              <Card className="p-2 h-fit">
                <Button
                  size="sm"
                  className="mb-2 w-full"
                  variant="outline"
                  onClick={() => selectCharacter(null)}
                >
                  <Plus className="h-4 w-4" />
                  New Character
                </Button>
                <ScrollArea className="max-h-[480px]">
                  <div className="space-y-1">
                    {characters.map((c) => (
                      <div
                        key={c.id}
                        className={cn(
                          "flex items-center gap-2 rounded-md px-3 py-2 text-sm cursor-pointer transition-colors",
                          selectedCharId === c.id
                            ? "bg-primary/12 font-medium text-foreground"
                            : "hover:bg-accent text-muted-foreground",
                        )}
                        onClick={() => selectCharacter(c)}
                      >
                        <CharacterAvatar
                          name={c.name}
                          avatarArtifactId={c.avatar_artifact_id}
                          mediaUrl={getMediaUrl}
                          size="sm"
                        />
                        <div className="min-w-0">
                          <div className="truncate">{formatCharacterName(c)}</div>
                          <div className="text-[11px] text-muted-foreground">v{c.version}</div>
                        </div>
                      </div>
                    ))}
                  </div>
                </ScrollArea>
              </Card>

              <Card>
                <CardHeader className="flex flex-row items-center justify-between">
                  <div>
                    <CardTitle>
                      {selectedCharId === "__new__" ? "New Character" : `Edit: ${charName}`}
                    </CardTitle>
                    <CardDescription>
                      Snapshots are copied when a room starts; edits update new rooms cleanly.
                    </CardDescription>
                  </div>
                  {selectedCharId !== "__new__" && (
                    <Button
                      size="sm"
                      variant="destructive"
                      disabled={photoControlsDisabled}
                      onClick={() => void deleteCharacter()}
                    >
                      <Trash2 className="h-4 w-4" />
                      Delete
                    </Button>
                  )}
                </CardHeader>
                <CardContent className="space-y-4">
                  <ProfilePhotoField
                    labelName={charName || "Character"}
                    avatarArtifactId={charAvatarArtifactId}
                    savedAvatarArtifactId={selectedChar?.avatar_artifact_id ?? ""}
                    mediaUrl={getMediaUrl}
                    fallbackIcon="bot"
                    uploading={uploadingAvatar}
                    disabled={photoControlsDisabled}
                    saveHint="Save to apply photo changes."
                    onUploadFile={(e) =>
                      void uploadAvatarPhoto(
                        e,
                        characterSelection,
                        setUploadingAvatar,
                        setCharAvatarArtifactId,
                        "character",
                      )
                    }
                    onRemove={() => {
                      setCharAvatarArtifactId("");
                      setBanner("");
                    }}
                  />
                  <div className="grid gap-3 sm:grid-cols-2">
                    <div className="space-y-1.5">
                      <Label htmlFor="char-name">Name</Label>
                      <Input
                        id="char-name"
                        value={charName}
                        onChange={(e) => setCharName(e.target.value)}
                        placeholder="Hana"
                      />
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor="char-role">Role</Label>
                      <Input
                        id="char-role"
                        value={charRole}
                        onChange={(e) => setCharRole(e.target.value)}
                        placeholder="Editor"
                      />
                    </div>
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="char-personality">Personality</Label>
                    <Textarea
                      id="char-personality"
                      value={personality}
                      onChange={(e) => setPersonality(e.target.value)}
                      placeholder="Warm, sharp-witted archivist who speaks concisely."
                    />
                  </div>
                  <div className="grid gap-4 md:grid-cols-2">
                    <div className="space-y-1.5">
                      <Label htmlFor="char-bg">Background</Label>
                      <Textarea
                        id="char-bg"
                        value={background}
                        onChange={(e) => setBackground(e.target.value)}
                      />
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor="char-app">Appearance</Label>
                      <Textarea
                        id="char-app"
                        value={appearance}
                        onChange={(e) => setAppearance(e.target.value)}
                      />
                    </div>
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="char-values">Initial Values (one per line)</Label>
                    <Textarea
                      id="char-values"
                      value={initialValuesText}
                      onChange={(e) => setInitialValuesText(e.target.value)}
                      placeholder="Keep promises carefully.&#10;Verify coordinates before acting."
                    />
                  </div>
                  <div className="grid gap-4 md:grid-cols-2">
                    <div className="space-y-1.5">
                      <Label htmlFor="char-long-goals">
                        Initial Long-term Goals (one per line, max 6)
                      </Label>
                      <Textarea
                        id="char-long-goals"
                        value={initialLongGoalsText}
                        onChange={(e) => setInitialLongGoalsText(e.target.value)}
                      />
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor="char-medium-goals">
                        Initial Medium-term Goals (one per line, max 8)
                      </Label>
                      <Textarea
                        id="char-medium-goals"
                        value={initialMediumGoalsText}
                        onChange={(e) => setInitialMediumGoalsText(e.target.value)}
                      />
                    </div>
                  </div>
                  {selectedChar && (selectedChar.values?.length ?? 0) > 0 && (
                    <Card className="space-y-2 p-3">
                      <CardTitle className="text-sm">
                        Current Consolidated Values (rev {selectedChar.values_revision ?? 0})
                      </CardTitle>
                      <ul className="list-disc space-y-1 pl-5 text-sm">
                        {selectedChar.values?.map((value) => (
                          <li key={value.id}>{value.text}</li>
                        ))}
                      </ul>
                    </Card>
                  )}
                  <div className="grid gap-4 md:grid-cols-2">
                    <div className="space-y-1.5 md:col-span-2">
                      <Label htmlFor="char-chat-provider">Chat Provider Filter</Label>
                      <select
                        id="char-chat-provider"
                        className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                        value={activeChatProviderFilter}
                        onChange={(e) => {
                          const prefix = e.target.value;
                          setChatProviderFilterEdited(true);
                          setChatProviderFilter(prefix);
                          const modelId = chatModelForProvider(models, prefix, chatModel);
                          if (modelId !== chatModel) changeChatModel(modelId);
                        }}
                      >
                        <option value="">All providers</option>
                        {enabledProviders.map((provider) => (
                          <option key={provider.prefix} value={provider.prefix}>
                            {`${provider.id} (${provider.prefix}/)${provider.type === "acp" ? " [ACP]" : ""}`}
                          </option>
                        ))}
                      </select>
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor="char-chat-model">Chat Model Override</Label>
                      <ModelSelect
                        key={`${selectedCharId}:${activeChatProviderFilter}`}
                        id="char-chat-model"
                        value={chatModel}
                        onChange={(modelId) => {
                          setChatProviderFilterEdited(true);
                          setChatProviderFilter(activeChatProviderFilter);
                          changeChatModel(modelId);
                        }}
                        options={filterModelsByProvider(models, activeChatProviderFilter).map((m) => ({
                          id: m.id,
                          label: m.owned_by ? `${m.id} (${m.owned_by})` : m.id,
                        }))}
                        emptyLabel="Default global role"
                        customPlaceholder={`${activeChatProviderFilter || "provider"}/chat-model`}
                      />
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor="char-chat-effort">Chat Reasoning Effort</Label>
                      <ReasoningSelect
                        id="char-chat-effort"
                        modelId={effectiveChatModel}
                        models={models}
                        value={reasoningEffort}
                        emptyLabel="Inherit global role default"
                        onChange={setReasoningEffort}
                      />
                    </div>
                    {(isACPModel(effectiveChatModel, models, providers) || acpMode) && (
                      <div className="space-y-1.5 md:col-span-2">
                        <Label htmlFor="char-acp-mode">ACP Mode</Label>
                        <select
                          id="char-acp-mode"
                          className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                          value={acpMode}
                          onChange={(e) => setACPMode(e.target.value)}
                        >
                          <option value="">
                            {chatACP?.default_mode
                              ? `Inherit provider default (${chatACP.default_mode})`
                              : "Inherit provider default"}
                          </option>
                          {acpModeOptions(effectiveChatModel, acpMode, models).map((mode) => (
                            <option key={mode} value={mode}>
                              {mode}
                            </option>
                          ))}
                        </select>
                        {!chatACP?.available_modes?.length && (
                          <Input
                            aria-label="Custom ACP mode"
                            placeholder="Custom ACP mode"
                            value={acpMode}
                            onChange={(e) => setACPMode(e.target.value)}
                          />
                        )}
                      </div>
                    )}
                    <div className="space-y-1.5">
                      <Label htmlFor="char-mem-model">Memory Model Override</Label>
                      <ModelSelect
                        id="char-mem-model"
                        value={memoryModel}
                        onChange={(v) => {
                          setMemoryModel(v);
                          const effMem =
                            v || defaultRoles.memory_model || chatModel || defaultRoles.chat_model || "";
                          setMemoryReasoningEffort((cur) =>
                            reconcileReasoningEffort(effMem, cur, models),
                          );
                        }}
                        options={models.map((m) => ({
                          id: m.id,
                          label: m.owned_by ? `${m.id} (${m.owned_by})` : m.id,
                        }))}
                        emptyLabel="Default global role"
                        customPlaceholder="provider/memory-model"
                      />
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor="char-mem-effort">Memory Reasoning Effort</Label>
                      <ReasoningSelect
                        id="char-mem-effort"
                        modelId={
                          memoryModel ||
                          defaultRoles.memory_model ||
                          chatModel ||
                          defaultRoles.chat_model ||
                          ""
                        }
                        models={models}
                        value={memoryReasoningEffort}
                        emptyLabel="Inherit global role default"
                        onChange={setMemoryReasoningEffort}
                      />
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor="char-recall-model">Recall Planner Model Override</Label>
                      <ModelSelect
                        id="char-recall-model"
                        value={recallPlannerModel}
                        onChange={setRecallPlannerModel}
                        options={models.map((m) => ({
                          id: m.id,
                          label: m.owned_by ? `${m.id} (${m.owned_by})` : m.id,
                        }))}
                        emptyLabel="Default global role"
                        customPlaceholder="provider/recall-model"
                      />
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor="char-decision-model">Decision Model Override</Label>
                      <ModelSelect
                        id="char-decision-model"
                        value={decisionModel}
                        onChange={setDecisionModel}
                        options={decisionModels.map((m) => ({
                          id: m.id,
                          label: m.label ? `${m.label} (${m.id})` : m.id,
                        }))}
                        emptyLabel="Default decisions model"
                        customPlaceholder="provider/decision-model"
                      />
                    </div>
                    <div className="space-y-1.5 md:col-span-2">
                      <Label htmlFor="char-approval">Approval Policy</Label>
                      <select
                        id="char-approval"
                        className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                        value={approvalOverride}
                        onChange={(e) => setApprovalOverride(e.target.value as "" | ApprovalMode)}
                      >
                        <option value="">Global default</option>
                        <option value="bypass">bypass</option>
                        <option value="auto-detection">auto-detection</option>
                        <option value="request">request</option>
                      </select>
                    </div>
                    <div className="space-y-2 md:col-span-2">
                      <Label htmlFor="char-tool-access">Tool Access</Label>
                      <select
                        id="char-tool-access"
                        className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                        value={toolAccessMode}
                        onChange={(e) => setToolAccessMode(e.target.value as CharacterToolAccess["mode"])}
                      >
                        <option value="all">All tools</option>
                        <option value="selected">Selected tools only</option>
                      </select>
                      {toolAccessMode === "selected" && (
                        <fieldset className="min-w-0 space-y-2">
                          <legend className="sr-only">Allowed tools</legend>
                          <p className="text-xs text-muted-foreground">
                            An empty selection disables all Q tools for this character.
                          </p>
                          {toolCatalogFailed && <p role="status" className="text-sm text-destructive">Could not load tools.</p>}
                          {!toolCatalog && !toolCatalogFailed && <p role="status" className="text-sm text-muted-foreground">Loading tools…</p>}
                          <div className="max-h-64 divide-y overflow-y-auto rounded-md border">
                            {toolCatalog?.map((tool) => (
                              <label key={tool.name} className="flex cursor-pointer items-start gap-2 p-2">
                                <input
                                  type="checkbox"
                                  className="mt-0.5 accent-primary"
                                  aria-label={tool.name}
                                  checked={selectedTools.includes(tool.name)}
                                  onChange={(e) => toggleTool(tool.name, e.target.checked)}
                                />
                                <span className="min-w-0">
                                  <span className="block break-all font-mono text-xs">{tool.name}</span>
                                  {tool.description && <span className="block text-xs text-muted-foreground">{tool.description}</span>}
                                </span>
                              </label>
                            ))}
                            {unavailableTools.map((name) => (
                              <label key={name} className="flex cursor-pointer items-center gap-2 p-2">
                                <input
                                  type="checkbox"
                                  className="accent-primary"
                                  aria-label={name}
                                  checked
                                  onChange={(e) => toggleTool(name, e.target.checked)}
                                />
                                <span className="break-all font-mono text-xs">{name}</span>
                                {toolCatalog && <span className="text-xs text-muted-foreground">Unavailable</span>}
                              </label>
                            ))}
                          </div>
                        </fieldset>
                      )}
                    </div>
                  </div>
                  <div className="flex justify-end">
                    <Button disabled={photoControlsDisabled} onClick={() => void saveCharacter()}>
                      <Save className="h-4 w-4" />
                      {selectedCharId === "__new__" ? "Create Character" : "Save Changes"}
                    </Button>
                  </div>
                </CardContent>
              </Card>
            </div>
          </TabsContent>

          <TabsContent value="personas">
            <div className="grid grid-cols-1 gap-5 md:grid-cols-[240px_1fr]">
              <Card className="p-2 h-fit">
                <Button
                  size="sm"
                  className="mb-2 w-full"
                  variant="outline"
                  onClick={() => selectPersona(null)}
                >
                  <Plus className="h-4 w-4" />
                  New Persona
                </Button>
                <div className="space-y-1">
                  {personas.map((p) => (
                    <div
                      key={p.id}
                      className={cn(
                        "flex items-center gap-2 rounded-md px-3 py-2 text-sm cursor-pointer transition-colors",
                        selectedPersonaId === p.id
                          ? "bg-primary/12 font-medium text-foreground"
                          : "hover:bg-accent text-muted-foreground",
                      )}
                      onClick={() => selectPersona(p)}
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
                        {p.is_default && <Badge variant="secondary">default</Badge>}
                      </div>
                    </div>
                  ))}
                </div>
              </Card>

              <Card>
                <CardHeader className="flex flex-row items-center justify-between">
                  <div>
                    <CardTitle>
                      {selectedPersonaId === "__new__" ? "New User Persona" : `Edit: ${personaName}`}
                    </CardTitle>
                    <CardDescription>
                      Represents your identity in conversations with characters.
                    </CardDescription>
                  </div>
                  {selectedPersonaId !== "__new__" && (
                    <Button
                      size="sm"
                      variant="destructive"
                      disabled={personaPhotoControlsDisabled}
                      onClick={() => void deletePersona()}
                    >
                      <Trash2 className="h-4 w-4" />
                      Delete
                    </Button>
                  )}
                </CardHeader>
                <CardContent className="space-y-4">
                  <ProfilePhotoField
                    labelName={personaName || "Persona"}
                    avatarArtifactId={personaAvatarArtifactId}
                    savedAvatarArtifactId={selectedPersona?.avatar_artifact_id ?? ""}
                    mediaUrl={getMediaUrl}
                    fallbackIcon="user"
                    uploading={uploadingPersonaAvatar}
                    disabled={personaPhotoControlsDisabled}
                    saveHint="Save to apply photo changes."
                    onUploadFile={(e) =>
                      void uploadAvatarPhoto(
                        e,
                        personaSelection,
                        setUploadingPersonaAvatar,
                        setPersonaAvatarArtifactId,
                        "persona",
                      )
                    }
                    onRemove={() => {
                      setPersonaAvatarArtifactId("");
                      setBanner("");
                    }}
                  />
                  <div className="space-y-1.5">
                    <Label htmlFor="p-name">Name</Label>
                    <Input
                      id="p-name"
                      value={personaName}
                      onChange={(e) => setPersonaName(e.target.value)}
                      placeholder="Alex"
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="p-desc">Description</Label>
                    <Textarea
                      id="p-desc"
                      value={personaDesc}
                      onChange={(e) => setPersonaDesc(e.target.value)}
                      placeholder="A late-night visitor carrying a notebook."
                    />
                  </div>
                  <div className="flex items-center gap-3">
                    <Switch
                      id="p-default"
                      checked={personaDefault}
                      onCheckedChange={setPersonaDefault}
                    />
                    <Label htmlFor="p-default">Default Persona</Label>
                  </div>
                  <Separator />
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
                          const hasProfile = Boolean(
                            cleanPersonaCharacterProfile(personaCharProfiles[character.id]),
                          );
                          return (
                            <Button
                              key={character.id}
                              type="button"
                              size="sm"
                              variant={selected ? "secondary" : "outline"}
                              aria-pressed={selected}
                              onClick={() => setSelectedProfileCharId(character.id)}
                            >
                              {formatCharacterName(character)}
                              {hasProfile && (
                                <>
                                  <span className="size-1.5 rounded-full bg-current" aria-hidden="true" />
                                  <span className="sr-only"> (profile defined)</span>
                                </>
                              )}
                            </Button>
                          );
                        })}
                      </div>
                    )}
                    {activeProfileCharacter && (
                      <div className="space-y-3 rounded-md border p-3">
                        <div className="flex items-center justify-between gap-2">
                          <h4 className="text-sm font-medium">{activeProfileCharacter.name}</h4>
                          {cleanPersonaCharacterProfile(activeProfile) && (
                            <Button
                              type="button"
                              size="sm"
                              variant="ghost"
                              onClick={() => updateActiveProfile({ first_impression: "", settings: "" })}
                            >
                              Clear
                            </Button>
                          )}
                        </div>
                        <div className="space-y-1.5">
                          <Label htmlFor="p-first-impression">First Impression</Label>
                          <Textarea
                            id="p-first-impression"
                            value={activeProfile?.first_impression ?? ""}
                            onChange={(e) => updateActiveProfile({ first_impression: e.target.value })}
                          />
                        </div>
                        <div className="space-y-1.5">
                          <Label htmlFor="p-character-settings">Persona Settings</Label>
                          <Textarea
                            id="p-character-settings"
                            value={activeProfile?.settings ?? ""}
                            onChange={(e) => updateActiveProfile({ settings: e.target.value })}
                          />
                        </div>
                      </div>
                    )}
                  </section>
                  <div className="flex justify-end">
                    <Button disabled={personaPhotoControlsDisabled} onClick={() => void savePersona()}>
                      <Save className="h-4 w-4" />
                      {selectedPersonaId === "__new__" ? "Create Persona" : "Save Persona"}
                    </Button>
                  </div>
                </CardContent>
              </Card>
            </div>
          </TabsContent>
        </Tabs>
      </div>
    </div>
  );
}
