import { useEffect, useState, type ChangeEvent } from "react";
import { Trash2 } from "lucide-react";
import { QAPIError, type QClient } from "@/client/api";
import type {
  ApprovalMode,
  Character,
  CharacterToolAccess,
  DecisionModelInfo,
  LLMRolesConfig,
  ModelInfo,
  ProviderSummary,
  ToolSummary,
} from "@/client/types";
import { GLASS_DANGER_CLASS, GLASS_PRIMARY_CLASS } from "@/components/app/glassStyles";
import { ModelSelect } from "@/components/app/ModelSelect";
import { ReasoningSelect } from "@/components/app/ReasoningSelect";
import { GlassActionButton, GlassButton } from "@/components/liquid-glass";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import { GlassSelect } from "@/components/liquid-glass/glass-select";
import {
  acpModeOptions,
  chatModelForProvider,
  filterModelsByProvider,
  findProviderForModel,
  isACPModel,
} from "@/features/characters/acpHelpers";
import { findDiscoveredModel, reconcileReasoningEffort } from "@/lib/reasoning";
import { ProfilePhotoField } from "./ProfilePhotoField";

const ALL_PROVIDERS_SENTINEL = "__q_all_providers__";
const INHERIT_ACP_SENTINEL = "__q_inherit_acp__";
const GLOBAL_APPROVAL_SENTINEL = "__q_global_approval__";

export function CharacterEditorForm({
  client,
  character,
  models,
  providers,
  defaultRoles,
  decisionModels,
  toolCatalog,
  toolCatalogFailed,
  onDirtyChange,
  onSaved,
  onRequestDelete,
  onNotifyError,
}: {
  client: QClient;
  character: Character | null;
  models: ModelInfo[];
  providers: ProviderSummary[];
  defaultRoles: LLMRolesConfig;
  decisionModels: DecisionModelInfo[];
  toolCatalog?: ToolSummary[];
  toolCatalogFailed: boolean;
  onDirtyChange?: (dirty: boolean) => void;
  onSaved: (saved: Character) => Promise<void>;
  onRequestDelete: (character: Character) => void;
  onNotifyError: (message: string) => void;
}) {
  const [name, setName] = useState(character?.name ?? "");
  const [role, setRole] = useState(character?.role ?? "");
  const [avatarArtifactId, setAvatarArtifactId] = useState(character?.avatar_artifact_id ?? "");
  const [uploadingAvatar, setUploadingAvatar] = useState(false);
  const [saving, setSaving] = useState(false);
  const [personality, setPersonality] = useState(character?.personality ?? "");
  const [background, setBackground] = useState(character?.background ?? "");
  const [appearance, setAppearance] = useState(character?.appearance ?? "");
  const [initialValuesText, setInitialValuesText] = useState(
    (character?.initial_values ?? []).join("\n"),
  );
  const [initialLongGoalsText, setInitialLongGoalsText] = useState(
    (character?.initial_goals?.long ?? []).join("\n"),
  );
  const [initialMediumGoalsText, setInitialMediumGoalsText] = useState(
    (character?.initial_goals?.medium ?? []).join("\n"),
  );
  const [chatModel, setChatModel] = useState(character?.model_prefs?.chat_model ?? "");
  const [chatProviderFilter, setChatProviderFilter] = useState("");
  const [chatProviderFilterEdited, setChatProviderFilterEdited] = useState(false);
  const [reasoningEffort, setReasoningEffort] = useState(
    character?.model_prefs?.reasoning_effort ?? "",
  );
  const [acpMode, setACPMode] = useState(character?.model_prefs?.acp_mode ?? "");
  const [memoryModel, setMemoryModel] = useState(character?.model_prefs?.memory_model ?? "");
  const [memoryReasoningEffort, setMemoryReasoningEffort] = useState(
    character?.model_prefs?.memory_reasoning_effort ?? "",
  );
  const [recallPlannerModel, setRecallPlannerModel] = useState(
    character?.model_prefs?.recall_planner_model ?? "",
  );
  const [decisionModel, setDecisionModel] = useState(
    character?.model_prefs?.decision_model ?? "",
  );
  const [approvalOverride, setApprovalOverride] = useState<"" | ApprovalMode>(
    character?.approval_policy_override ?? "",
  );
  const [toolAccessMode, setToolAccessMode] = useState<CharacterToolAccess["mode"]>(
    character?.tool_access?.mode ?? "all",
  );
  const [selectedTools, setSelectedTools] = useState<string[]>(
    character?.tool_access?.mode === "selected" ? (character.tool_access.tools ?? []) : [],
  );
  const [formError, setFormError] = useState("");

  const isDirty =
    name !== (character?.name ?? "") ||
    role !== (character?.role ?? "") ||
    avatarArtifactId !== (character?.avatar_artifact_id ?? "") ||
    personality !== (character?.personality ?? "") ||
    background !== (character?.background ?? "") ||
    appearance !== (character?.appearance ?? "") ||
    initialValuesText !== (character?.initial_values ?? []).join("\n") ||
    initialLongGoalsText !== (character?.initial_goals?.long ?? []).join("\n") ||
    initialMediumGoalsText !== (character?.initial_goals?.medium ?? []).join("\n") ||
    chatModel !== (character?.model_prefs?.chat_model ?? "") ||
    reasoningEffort !== (character?.model_prefs?.reasoning_effort ?? "") ||
    acpMode !== (character?.model_prefs?.acp_mode ?? "") ||
    memoryModel !== (character?.model_prefs?.memory_model ?? "") ||
    memoryReasoningEffort !== (character?.model_prefs?.memory_reasoning_effort ?? "") ||
    recallPlannerModel !== (character?.model_prefs?.recall_planner_model ?? "") ||
    decisionModel !== (character?.model_prefs?.decision_model ?? "") ||
    approvalOverride !== (character?.approval_policy_override ?? "") ||
    toolAccessMode !== (character?.tool_access?.mode ?? "all") ||
    JSON.stringify(selectedTools) !==
      JSON.stringify(
        character?.tool_access?.mode === "selected" ? (character.tool_access.tools ?? []) : [],
      );

  useEffect(() => {
    onDirtyChange?.(isDirty);
  }, [isDirty, onDirtyChange]);

  const effectiveChatModel = chatModel || defaultRoles.chat_model || "";
  const chatACP = findDiscoveredModel(effectiveChatModel, models)?.capabilities?.acp;
  const enabledProviders = providers.filter((provider) => provider.enabled);
  const chatProvider = chatProviderFilterEdited
    ? enabledProviders.find((provider) => provider.prefix === chatProviderFilter)
    : findProviderForModel(chatModel, enabledProviders);
  const activeChatProviderFilter = chatProvider?.prefix ?? "";

  const unavailableTools = selectedTools.filter(
    (toolName) => !toolCatalog?.some((tool) => tool.name === toolName),
  );

  const toggleTool = (toolName: string, checked: boolean) => {
    setSelectedTools((tools) =>
      checked ? (tools.includes(toolName) ? tools : [...tools, toolName]) : tools.filter((t) => t !== toolName),
    );
  };

  const changeChatModel = (modelId: string) => {
    setChatModel(modelId);
    const nextEffectiveChatModel = modelId || defaultRoles.chat_model || "";
    setReasoningEffort((cur) => reconcileReasoningEffort(nextEffectiveChatModel, cur, models));
    if (!isACPModel(nextEffectiveChatModel, models, providers)) setACPMode("");
    if (!memoryModel) {
      const nextEffectiveMemoryModel = defaultRoles.memory_model || nextEffectiveChatModel;
      setMemoryReasoningEffort((cur) =>
        reconcileReasoningEffort(nextEffectiveMemoryModel, cur, models),
      );
    }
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
      const msg = "Character name is required.";
      setFormError(msg);
      onNotifyError(msg);
      throw new Error(msg);
    }
    setFormError("");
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
    const toolAccess: CharacterToolAccess =
      toolAccessMode === "all" ? { mode: "all" } : { mode: "selected", tools: selectedTools };
    const payload = {
      name: name.trim(),
      role: role.trim(),
      avatar_artifact_id: avatarArtifactId,
      personality,
      background,
      appearance,
      initial_values: values,
      initial_goals: { long, medium },
      model_prefs: hasPrefs ? builtPrefs : character ? {} : undefined,
      ...(approvalOverride ? { approval_policy_override: approvalOverride } : {}),
      tool_access: toolAccess,
    };

    setSaving(true);
    try {
      const saved = character
        ? await client.patchCharacter(character.id, {
            ...payload,
            expected_version: character.version,
          })
        : await client.createCharacter(payload);
      await onSaved(saved);
    } catch (err) {
      const msg =
        err instanceof QAPIError ? `${err.code}: ${err.message}` : "Failed to save character";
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
            {character ? `Edit: ${name || character.name}` : "New Character"}
          </h2>
          <p className="text-sm text-muted-foreground">
            Snapshots are copied when a room starts; edits update new rooms cleanly.
          </p>
        </div>
        {character && (
          <GlassButton
            type="button"
            size="sm"
            material="tinted"
            icon={<Trash2 aria-hidden="true" />}
            iconPosition="start"
            disabled={photoControlsDisabled}
            onClick={() => onRequestDelete(character)}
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
        labelName={name || "Character"}
        avatarArtifactId={avatarArtifactId}
        savedAvatarArtifactId={character?.avatar_artifact_id ?? ""}
        mediaUrl={(id) => client.mediaUrl(id)}
        fallbackIcon="bot"
        uploading={uploadingAvatar}
        disabled={photoControlsDisabled}
        saveHint="Save to apply photo changes."
        onUploadFile={(e) => void handleUploadPhoto(e)}
        onRemove={() => setAvatarArtifactId("")}
      />

      <div className="grid gap-3 sm:grid-cols-2">
        <div className="space-y-1.5">
          <label htmlFor="char-name" className="text-sm font-medium">
            Name
          </label>
          <GlassInput
            id="char-name"
            size="sm"
            value={name}
            onValueChange={setName}
            placeholder="Hana"
            className="w-full"
          />
        </div>
        <div className="space-y-1.5">
          <label htmlFor="char-role" className="text-sm font-medium">
            Role
          </label>
          <GlassInput
            id="char-role"
            size="sm"
            value={role}
            onValueChange={setRole}
            placeholder="Editor"
            className="w-full"
          />
        </div>
      </div>

      <div className="space-y-1.5">
        <label htmlFor="char-personality" className="text-sm font-medium">
          Personality
        </label>
        <textarea
          id="char-personality"
          value={personality}
          onChange={(e) => setPersonality(e.target.value)}
          placeholder="Warm, sharp-witted archivist who speaks concisely."
          className={textareaClass}
        />
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        <div className="space-y-1.5">
          <label htmlFor="char-bg" className="text-sm font-medium">
            Background
          </label>
          <textarea
            id="char-bg"
            value={background}
            onChange={(e) => setBackground(e.target.value)}
            className={textareaClass}
          />
        </div>
        <div className="space-y-1.5">
          <label htmlFor="char-app" className="text-sm font-medium">
            Appearance
          </label>
          <textarea
            id="char-app"
            value={appearance}
            onChange={(e) => setAppearance(e.target.value)}
            className={textareaClass}
          />
        </div>
      </div>

      <div className="space-y-1.5">
        <label htmlFor="char-values" className="text-sm font-medium">
          Initial Values (one per line)
        </label>
        <textarea
          id="char-values"
          value={initialValuesText}
          onChange={(e) => setInitialValuesText(e.target.value)}
          placeholder={"Keep promises carefully.\nVerify coordinates before acting."}
          className={textareaClass}
        />
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        <div className="space-y-1.5">
          <label htmlFor="char-long-goals" className="text-sm font-medium">
            Initial Long-term Goals (one per line, max 6)
          </label>
          <textarea
            id="char-long-goals"
            value={initialLongGoalsText}
            onChange={(e) => setInitialLongGoalsText(e.target.value)}
            className={textareaClass}
          />
        </div>
        <div className="space-y-1.5">
          <label htmlFor="char-medium-goals" className="text-sm font-medium">
            Initial Medium-term Goals (one per line, max 8)
          </label>
          <textarea
            id="char-medium-goals"
            value={initialMediumGoalsText}
            onChange={(e) => setInitialMediumGoalsText(e.target.value)}
            className={textareaClass}
          />
        </div>
      </div>

      {character && (character.values?.length ?? 0) > 0 && (
        <div className="space-y-2 rounded-xl border border-border bg-background/80 p-3.5">
          <div className="text-sm font-semibold">
            Current Consolidated Values (rev {character.values_revision ?? 0})
          </div>
          <ul className="list-disc space-y-1 pl-5 text-sm">
            {character.values?.map((value) => (
              <li key={value.id}>{value.text}</li>
            ))}
          </ul>
        </div>
      )}

      <div className="grid gap-4 md:grid-cols-2">
        <div className="md:col-span-2">
          <GlassSelect
            label="Chat Provider Filter"
            value={activeChatProviderFilter || ALL_PROVIDERS_SENTINEL}
            options={[
              { value: ALL_PROVIDERS_SENTINEL, label: "All providers" },
              ...enabledProviders.map((provider) => ({
                value: provider.prefix,
                label: `${provider.id} (${provider.prefix}/)${provider.type === "acp" ? " [ACP]" : ""}`,
              })),
            ]}
            onValueChange={(next) => {
              const prefix = next === null || next === ALL_PROVIDERS_SENTINEL ? "" : next;
              setChatProviderFilterEdited(true);
              setChatProviderFilter(prefix);
              const modelId = chatModelForProvider(models, prefix, chatModel);
              if (modelId !== chatModel) changeChatModel(modelId);
            }}
            className="w-full"
          />
        </div>

        <ModelSelect
          key={`${character?.id ?? "__new__"}:${activeChatProviderFilter}`}
          id="char-chat-model"
          label="Chat Model Override"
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

        <ReasoningSelect
          id="char-chat-effort"
          label="Chat Reasoning Effort"
          modelId={effectiveChatModel}
          models={models}
          value={reasoningEffort}
          emptyLabel="Inherit global role default"
          onChange={setReasoningEffort}
        />

        {(isACPModel(effectiveChatModel, models, providers) || acpMode) && (
          <div className="space-y-2 md:col-span-2">
            <GlassSelect
              label="ACP Mode"
              value={acpMode || INHERIT_ACP_SENTINEL}
              options={[
                {
                  value: INHERIT_ACP_SENTINEL,
                  label: chatACP?.default_mode
                    ? `Inherit provider default (${chatACP.default_mode})`
                    : "Inherit provider default",
                },
                ...acpModeOptions(effectiveChatModel, acpMode, models).map((mode) => ({
                  value: mode,
                  label: mode,
                })),
              ]}
              onValueChange={(next) =>
                setACPMode(next === null || next === INHERIT_ACP_SENTINEL ? "" : next)
              }
              className="w-full"
            />
            {!chatACP?.available_modes?.length && (
              <GlassInput
                size="sm"
                aria-label="Custom ACP mode"
                placeholder="Custom ACP mode"
                value={acpMode}
                onValueChange={setACPMode}
                className="w-full"
              />
            )}
          </div>
        )}

        <ModelSelect
          id="char-mem-model"
          label="Memory Model Override"
          value={memoryModel}
          onChange={(v) => {
            setMemoryModel(v);
            const effMem =
              v || defaultRoles.memory_model || chatModel || defaultRoles.chat_model || "";
            setMemoryReasoningEffort((cur) => reconcileReasoningEffort(effMem, cur, models));
          }}
          options={models.map((m) => ({
            id: m.id,
            label: m.owned_by ? `${m.id} (${m.owned_by})` : m.id,
          }))}
          emptyLabel="Default global role"
          customPlaceholder="provider/memory-model"
        />

        <ReasoningSelect
          id="char-mem-effort"
          label="Memory Reasoning Effort"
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

        <ModelSelect
          id="char-recall-model"
          label="Recall Planner Model Override"
          value={recallPlannerModel}
          onChange={setRecallPlannerModel}
          options={models.map((m) => ({
            id: m.id,
            label: m.owned_by ? `${m.id} (${m.owned_by})` : m.id,
          }))}
          emptyLabel="Default global role"
          customPlaceholder="provider/recall-model"
        />

        <ModelSelect
          id="char-decision-model"
          label="Decision Model Override"
          value={decisionModel}
          onChange={setDecisionModel}
          options={decisionModels.map((m) => ({
            id: m.id,
            label: m.label ? `${m.label} (${m.id})` : m.id,
          }))}
          emptyLabel="Default decisions model"
          customPlaceholder="provider/decision-model"
        />

        <div className="md:col-span-2">
          <GlassSelect
            label="Approval Policy"
            value={approvalOverride || GLOBAL_APPROVAL_SENTINEL}
            options={[
              { value: GLOBAL_APPROVAL_SENTINEL, label: "Global default" },
              { value: "bypass", label: "bypass" },
              { value: "auto-detection", label: "auto-detection" },
              { value: "request", label: "request" },
            ]}
            onValueChange={(next) =>
              setApprovalOverride(
                next === null || next === GLOBAL_APPROVAL_SENTINEL ? "" : (next as ApprovalMode),
              )
            }
            className="w-full"
          />
        </div>

        <div className="space-y-2 md:col-span-2">
          <GlassSelect
            label="Tool Access"
            value={toolAccessMode}
            options={[
              { value: "all", label: "All tools" },
              { value: "selected", label: "Selected tools only" },
            ]}
            onValueChange={(next) => {
              if (next === "all" || next === "selected") setToolAccessMode(next);
            }}
            className="w-full"
          />
          {toolAccessMode === "selected" && (
            <fieldset className="min-w-0 space-y-2">
              <legend className="sr-only">Allowed tools</legend>
              <p className="text-xs text-muted-foreground">
                An empty selection disables all Q tools for this character.
              </p>
              {toolCatalogFailed && (
                <p role="status" className="text-sm text-destructive">
                  Could not load tools.
                </p>
              )}
              {!toolCatalog && !toolCatalogFailed && (
                <p role="status" className="text-sm text-muted-foreground">
                  Loading tools…
                </p>
              )}
              <div className="max-h-64 divide-y divide-border/70 overflow-y-auto rounded-xl border border-border bg-background/90">
                {toolCatalog?.map((tool) => (
                  <label key={tool.name} className="flex cursor-pointer items-start gap-2.5 p-2.5">
                    <input
                      type="checkbox"
                      className="mt-0.5 accent-primary"
                      aria-label={tool.name}
                      checked={selectedTools.includes(tool.name)}
                      onChange={(e) => toggleTool(tool.name, e.target.checked)}
                    />
                    <span className="min-w-0">
                      <span className="block break-all font-mono text-xs">{tool.name}</span>
                      {tool.description && (
                        <span className="block text-xs text-muted-foreground">
                          {tool.description}
                        </span>
                      )}
                    </span>
                  </label>
                ))}
                {unavailableTools.map((toolName) => (
                  <label key={toolName} className="flex cursor-pointer items-center gap-2.5 p-2.5">
                    <input
                      type="checkbox"
                      className="accent-primary"
                      aria-label={toolName}
                      checked
                      onChange={(e) => toggleTool(toolName, e.target.checked)}
                    />
                    <span className="break-all font-mono text-xs">{toolName}</span>
                    {toolCatalog && (
                      <span className="text-xs text-muted-foreground">Unavailable</span>
                    )}
                  </label>
                ))}
              </div>
            </fieldset>
          )}
        </div>
      </div>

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
          {character ? "Save Changes" : "Create Character"}
        </GlassActionButton>
      </div>
    </div>
  );
}
