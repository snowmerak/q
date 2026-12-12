import { useState } from "react";
import { FolderOpen, X } from "lucide-react";
import type { QClient } from "@/client/api";
import type {
  ApprovalMode,
  Character,
  DecisionModelInfo,
  LLMRolesConfig,
  ModelInfo,
  ProviderSummary,
  RoomDetail,
} from "@/client/types";
import { DirectoryPickerDialog } from "@/components/app/DirectoryPickerDialog";
import { GLASS_PRIMARY_CLASS } from "@/components/app/glassStyles";
import { ModelSelect } from "@/components/app/ModelSelect";
import { ReasoningSelect } from "@/components/app/ReasoningSelect";
import { GlassButton } from "@/components/liquid-glass";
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
import {
  acpModeOptions,
  chatModelForProvider,
  filterModelsByProvider,
  findProviderForModel,
  isACPModel,
} from "@/features/characters/acpHelpers";
import { findDiscoveredModel, reconcileReasoningEffort } from "@/lib/reasoning";
import { formatCharacterName } from "@/lib/utils";

const INHERIT_SENTINEL = "__q_inherit__";
const ALL_PROVIDERS_SENTINEL = "__q_all_providers__";

function RoomEditForm({
  client,
  detail,
  characters,
  models,
  providers,
  defaultRoles,
  decisionModels,
  onClose,
  onSaved,
}: {
  client: QClient;
  detail: RoomDetail;
  characters: Character[];
  models: ModelInfo[];
  providers: ProviderSummary[];
  defaultRoles: LLMRolesConfig;
  decisionModels: DecisionModelInfo[];
  onClose: () => void;
  onSaved: (roomId: string) => void;
}) {
  const directPrefs =
    detail.room.mode === "direct"
      ? detail.members.find((m) => m.active)?.character_snapshot.model_prefs
      : undefined;
  const initialChatModel = detail.room.model_overrides?.chat_model ?? "";
  const initialProvider = findProviderForModel(initialChatModel, providers);

  const [title, setTitle] = useState(detail.room.title);
  const [workDir, setWorkDir] = useState(detail.room.work_dir ?? "");
  const [approvalOverride, setApprovalOverride] = useState<"" | ApprovalMode>(
    detail.room.approval_mode_override ?? "",
  );
  const [characterIds, setCharacterIds] = useState<string[]>(
    detail.members.filter((m) => m.active).map((m) => m.character_id),
  );
  const [maxTurns, setMaxTurns] = useState(detail.room.max_turns_per_input || 3);
  const [chatModel, setChatModel] = useState(initialChatModel);
  const [chatProviderFilter, setChatProviderFilter] = useState(
    initialProvider?.enabled ? initialProvider.prefix : "",
  );
  const [chatReasoning, setChatReasoning] = useState(
    detail.room.model_overrides?.reasoning_effort ?? "",
  );
  const [acpMode, setAcpMode] = useState(detail.room.model_overrides?.acp_mode ?? "");
  const [memoryModel, setMemoryModel] = useState(
    detail.room.model_overrides?.memory_model ?? "",
  );
  const [memoryReasoning, setMemoryReasoning] = useState(
    detail.room.model_overrides?.memory_reasoning_effort ?? "",
  );
  const [decisionModel, setDecisionModel] = useState(
    detail.room.model_overrides?.decision_model ?? "",
  );
  const [dirPickerOpen, setDirPickerOpen] = useState(false);
  const [saving, setSaving] = useState(false);
  const [errorMsg, setErrorMsg] = useState("");

  const changeChatModel = (modelId: string) => {
    setChatModel(modelId);
    const nextEffectiveChatModel =
      modelId || directPrefs?.chat_model || defaultRoles.chat_model || "";
    setChatReasoning((cur) => reconcileReasoningEffort(nextEffectiveChatModel, cur, models));
    if (!isACPModel(nextEffectiveChatModel, models, providers)) setAcpMode("");
  };

  const toggleCharacter = (charId: string, checked: boolean) => {
    setCharacterIds((prev) =>
      checked
        ? prev.includes(charId)
          ? prev
          : [...prev, charId]
        : prev.filter((id) => id !== charId),
    );
  };

  const handleSave = async () => {
    if (!title.trim()) return;
    if (detail.room.mode === "group" && characterIds.length === 0) {
      setErrorMsg("Group rooms require at least one active character.");
      return;
    }
    const hasModelOverrides =
      chatModel ||
      chatReasoning ||
      acpMode ||
      memoryModel ||
      memoryReasoning ||
      decisionModel;
    const modelOverrides = hasModelOverrides
      ? {
          ...(chatModel ? { chat_model: chatModel } : {}),
          ...(chatReasoning ? { reasoning_effort: chatReasoning } : {}),
          ...(acpMode ? { acp_mode: acpMode } : {}),
          ...(memoryModel ? { memory_model: memoryModel } : {}),
          ...(memoryReasoning ? { memory_reasoning_effort: memoryReasoning } : {}),
          ...(decisionModel ? { decision_model: decisionModel } : {}),
        }
      : {};

    setSaving(true);
    setErrorMsg("");
    try {
      await client.patchRoom(detail.room.id, {
        expected_version: detail.room.version,
        title: title.trim(),
        work_dir: workDir.trim(),
        ...(approvalOverride ? { approval_mode_override: approvalOverride } : {}),
        model_overrides: modelOverrides,
        ...(detail.room.mode === "group"
          ? {
              character_ids: characterIds,
              max_turns_per_input: Math.max(1, Math.min(20, maxTurns || 3)),
            }
          : {}),
      });
      onSaved(detail.room.id);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to update room");
    } finally {
      setSaving(false);
    }
  };

  const effectiveRoomChatModel =
    chatModel || directPrefs?.chat_model || defaultRoles.chat_model || "";
  const chatACP = findDiscoveredModel(effectiveRoomChatModel, models)?.capabilities?.acp;
  const directACPMode = directPrefs?.acp_mode;
  const inheritedACPModeLabel = directACPMode
    ? `Inherit character mode (${directACPMode})`
    : chatACP?.default_mode
      ? `Inherit provider default (${chatACP.default_mode})`
      : "Inherit provider default";
  const effectiveRoomMemoryModel =
    memoryModel ||
    directPrefs?.memory_model ||
    defaultRoles.memory_model ||
    effectiveRoomChatModel;
  const llmOptions = models.map((m) => ({
    id: m.id,
    label: m.owned_by ? `${m.id} (${m.owned_by})` : m.id,
  }));
  const enabledProviders = providers.filter((provider) => provider.enabled);

  return (
    <>
      <GlassDialogTitle>Room Settings</GlassDialogTitle>
      <GlassDialogDescription>
        Update the title, working directory, approval policy, and model settings.
      </GlassDialogDescription>

      <div className="min-h-0 flex-1 space-y-3 overflow-x-hidden overflow-y-auto px-0.5 pr-1.5">
        <div className="space-y-1.5">
          <label htmlFor="edit-room-title" className="text-sm font-medium text-foreground">
            Room Title
          </label>
          <GlassInput
            id="edit-room-title"
            size="sm"
            value={title}
            onValueChange={setTitle}
            className="w-full"
          />
        </div>

        <div className="space-y-1.5">
          <label htmlFor="edit-room-workdir" className="text-sm font-medium text-foreground">
            Working Directory (optional)
          </label>
          <div className="flex items-center gap-2">
            <GlassInput
              id="edit-room-workdir"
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
          label="Approval Mode Override"
          value={approvalOverride || INHERIT_SENTINEL}
          options={[
            { value: INHERIT_SENTINEL, label: "Inherit Global / Character Policy" },
            { value: "bypass", label: "bypass" },
            { value: "auto-detection", label: "auto-detection" },
            { value: "request", label: "request" },
          ]}
          onValueChange={(next) =>
            setApprovalOverride(
              next === null || next === INHERIT_SENTINEL ? "" : (next as ApprovalMode),
            )
          }
          className="w-full"
        />

        <div className="space-y-4 pt-1">
          <div className="space-y-3 border-t border-border/50 pt-3">
            <GlassSelect
              label="Chat Provider Filter"
              value={chatProviderFilter || ALL_PROVIDERS_SENTINEL}
              options={[
                { value: ALL_PROVIDERS_SENTINEL, label: "All providers" },
                ...enabledProviders.map((provider) => ({
                  value: provider.prefix,
                  label: `${provider.id} (${provider.prefix}/)${provider.type === "acp" ? " [ACP]" : ""}`,
                })),
              ]}
              onValueChange={(next) => {
                const prefix = next === null || next === ALL_PROVIDERS_SENTINEL ? "" : next;
                setChatProviderFilter(prefix);
                const modelId = chatModelForProvider(models, prefix, chatModel);
                if (modelId !== chatModel) changeChatModel(modelId);
              }}
              className="w-full"
            />

            <div className="grid items-start gap-3 md:grid-cols-2">
              <ModelSelect
                key={chatProviderFilter}
                id="edit-room-chat-model"
                label="Chat Model Override"
                value={chatModel}
                options={filterModelsByProvider(models, chatProviderFilter).map((m) => ({
                  id: m.id,
                  label: m.owned_by ? `${m.id} (${m.owned_by})` : m.id,
                }))}
                emptyLabel="Inherit Character / Global"
                customPlaceholder={`${chatProviderFilter || "provider"}/chat-model`}
                onChange={changeChatModel}
              />

              <ReasoningSelect
                id="edit-room-chat-effort"
                label="Chat Reasoning Effort"
                modelId={effectiveRoomChatModel}
                models={models}
                value={chatReasoning}
                emptyLabel="Inherit Character / Global"
                onChange={setChatReasoning}
              />
            </div>

            {(isACPModel(effectiveRoomChatModel, models, providers) || acpMode) && (
              <div className="min-w-0 space-y-2">
                <GlassSelect
                  label="ACP Mode Override"
                  value={acpMode || INHERIT_SENTINEL}
                  options={[
                    { value: INHERIT_SENTINEL, label: inheritedACPModeLabel },
                    ...acpModeOptions(effectiveRoomChatModel, acpMode, models).map((mode) => ({
                      value: mode,
                      label: mode,
                    })),
                  ]}
                  onValueChange={(next) =>
                    setAcpMode(next === null || next === INHERIT_SENTINEL ? "" : next)
                  }
                  className="w-full"
                />
                {!chatACP?.available_modes?.length && (
                  <GlassInput
                    size="sm"
                    aria-label="Custom ACP mode override"
                    placeholder="Custom ACP mode"
                    value={acpMode}
                    onValueChange={setAcpMode}
                    className="w-full"
                  />
                )}
              </div>
            )}
          </div>

          <div className="border-t border-border/50 pt-3">
            <div className="grid items-start gap-3 md:grid-cols-2">
              <ModelSelect
                id="edit-room-mem-model"
                label="Memory Model Override"
                value={memoryModel}
                options={llmOptions}
                emptyLabel="Inherit Character / Global"
                customPlaceholder="provider/memory-model"
                onChange={(v) => {
                  setMemoryModel(v);
                  const nextEffMem =
                    v ||
                    directPrefs?.memory_model ||
                    defaultRoles.memory_model ||
                    effectiveRoomChatModel;
                  setMemoryReasoning((cur) => reconcileReasoningEffort(nextEffMem, cur, models));
                }}
              />

              <ReasoningSelect
                id="edit-room-mem-effort"
                label="Memory Reasoning Effort"
                modelId={effectiveRoomMemoryModel}
                models={models}
                value={memoryReasoning}
                emptyLabel="Inherit Character / Global"
                onChange={setMemoryReasoning}
              />
            </div>
          </div>

          <div className="border-t border-border/50 pt-3">
            <ModelSelect
              id="edit-room-dec-model"
              label="Decision Model Override"
              value={decisionModel}
              options={decisionModels.map((m) => ({
                id: m.id,
                label: m.label ? `${m.label} (${m.id})` : m.id,
              }))}
              emptyLabel="Inherit Character / Global"
              customPlaceholder="provider/decision-model"
              onChange={setDecisionModel}
            />
          </div>
        </div>

        {detail.room.mode === "group" && (
          <>
            <div className="space-y-1.5">
              <span className="text-sm font-medium text-foreground">
                Active Characters ({characterIds.length} selected)
              </span>
              <div className="max-h-36 space-y-2 overflow-y-auto rounded-xl border border-border bg-background/85 p-3">
                {characters.map((c) => (
                  <Checkbox
                    key={c.id}
                    size="sm"
                    checked={characterIds.includes(c.id)}
                    onChange={(checked) => toggleCharacter(c.id, checked)}
                    label={formatCharacterName(c)}
                  />
                ))}
              </div>
            </div>
            <div className="space-y-1.5">
              <label htmlFor="edit-room-max-turns" className="text-sm font-medium text-foreground">
                Max Character Turns per Input
              </label>
              <GlassInput
                id="edit-room-max-turns"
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
        <GlassButton type="button" disabled={saving} onClick={onClose}>
          Cancel
        </GlassButton>
        <GlassButton
          type="button"
          material="tinted"
          disabled={
            saving ||
            !title.trim() ||
            (detail.room.mode === "group" && characterIds.length === 0)
          }
          onClick={() => void handleSave()}
          className={GLASS_PRIMARY_CLASS}
        >
          {saving ? "Saving…" : "Save Changes"}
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

export function RoomEditDialog({
  open,
  onOpenChange,
  client,
  detail,
  characters,
  models,
  providers,
  defaultRoles,
  decisionModels,
  onSaved,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  client: QClient;
  detail: RoomDetail | null;
  characters: Character[];
  models: ModelInfo[];
  providers: ProviderSummary[];
  defaultRoles: LLMRolesConfig;
  decisionModels: DecisionModelInfo[];
  onSaved: (roomId: string) => void;
}) {
  return (
    <GlassDialog open={open} onOpenChange={onOpenChange}>
      <GlassDialogContent className="flex max-h-[88dvh] w-[min(38rem,calc(100%-2rem))] flex-col overflow-hidden">
        {open && detail && (
          <RoomEditForm
            key={`${detail.room.id}:${detail.room.version}`}
            client={client}
            detail={detail}
            characters={characters}
            models={models}
            providers={providers}
            defaultRoles={defaultRoles}
            decisionModels={decisionModels}
            onClose={() => onOpenChange(false)}
            onSaved={onSaved}
          />
        )}
      </GlassDialogContent>
    </GlassDialog>
  );
}
