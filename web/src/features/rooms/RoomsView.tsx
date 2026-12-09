import { useCallback, useEffect, useRef, useState, type KeyboardEvent } from "react";
import {
  AlertTriangle,
  ArrowLeft,
  Bot,
  Brain,
  ChevronRight,
  FolderOpen,
  MessageSquarePlus,
  PanelRight,
  RotateCcw,
  Send,
  SlidersHorizontal,
  Square,
  Trash2,
  X,
  Zap,
} from "lucide-react";
import type { QClient } from "@/client/api";
import { QAPIError } from "@/client/api";
import { subscribeRoomStream } from "@/client/sse";
import type {
  ApprovalMode,
  Character,
  DecisionModelInfo,
  LLMRolesConfig,
  MessageBubble,
  ModelInfo,
  Persona,
  ProviderSummary,
  RoomDetail,
  RoomMemoriesResponse,
  RoomMode,
  RoomSummary,
  ToolInvocation,
  UsageSummary,
  UserQuestion,
} from "@/client/types";
import { ThemeSwitcher } from "@/components/theme-switcher";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { CharacterAvatar } from "@/components/ui/character-avatar";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { DirectoryPickerDialog } from "@/components/ui/directory-picker-dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { MarkdownContent } from "@/components/ui/markdown-content";
import { ModelSelect } from "@/components/ui/model-select";
import {
  findDiscoveredModel,
  ReasoningSelect,
  reconcileReasoningEffort,
} from "@/components/ui/reasoning-select";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Textarea } from "@/components/ui/textarea";
import {
  acpModeOptions,
  chatModelForProvider,
  filterModelsByProvider,
  findProviderForModel,
  isACPModel,
} from "@/features/characters/acpHelpers";
import { RoomInspectorBody } from "@/features/rooms/RoomInspectorBody";
import { RoomSidePanel } from "@/features/rooms/RoomSidePanel";
import {
  ApprovalRequestCard,
  LoomArtifactDrawer,
  TurnActivityDisclosure,
  UserQuestionCard,
} from "@/features/tools/ToolCards";
import { createRequestId } from "@/lib/requestId";
import { cn, formatCharacterName } from "@/lib/utils";
import { groupTimelineActivity, mergeToolInvocations } from "./timelineActivity";

interface StreamingBubble {
  messageId: string;
  actorId: string;
  actorName: string;
  content: string;
}

interface ThinkingStream {
  turnId: string;
  actorId: string;
  actorName: string;
  content: string;
}

export function RoomsView({
  client,
  mobile = false,
  healthy = null,
}: {
  client: QClient;
  mobile?: boolean;
  healthy?: boolean | null;
}) {
  const [rooms, setRooms] = useState<RoomSummary[]>([]);
  const [selectedRoomId, setSelectedRoomId] = useState<string>("");
  const [mobileView, setMobileView] = useState<"list" | "chat">("list");
  const [mobileInspectorOpen, setMobileInspectorOpen] = useState<boolean>(false);
  const [deleteConfirmRoom, setDeleteConfirmRoom] = useState<RoomSummary | null>(null);
  const [dirPickerTarget, setDirPickerTarget] = useState<"create" | "edit" | null>(null);

  const [detail, setDetail] = useState<RoomDetail | null>(null);
  const [messages, setMessages] = useState<MessageBubble[]>([]);
  const [nextBeforeSeq, setNextBeforeSeq] = useState<number | undefined>();
  const [memories, setMemories] = useState<RoomMemoriesResponse | null>(null);
  const [roomUsage, setRoomUsage] = useState<UsageSummary | null>(null);
  const [toolInvocations, setToolInvocations] = useState<ToolInvocation[]>([]);
  const [pendingApprovals, setPendingApprovals] = useState<ToolInvocation[]>([]);
  const [pendingQuestions, setPendingQuestions] = useState<UserQuestion[]>([]);
  const [openArtifactId, setOpenArtifactId] = useState<string | null>(null);
  const [streaming, setStreaming] = useState<StreamingBubble | null>(null);
  const [liveThinking, setLiveThinking] = useState<ThinkingStream | null>(null);
  const [actorPhase, setActorPhase] = useState<string>("");
  const [composerText, setComposerText] = useState<string>("");
  const [showInspector, setShowInspector] = useState<boolean>(false);
  const [workspaceRevision, setWorkspaceRevision] = useState(0);
  const [errorMsg, setErrorMsg] = useState<string>("");
  const [compacting, setCompacting] = useState(false);
  const [compactionNotice, setCompactionNotice] = useState("");
  const [busySubmit, setBusySubmit] = useState<boolean>(false);

  const [createOpen, setCreateOpen] = useState<boolean>(false);
  const [personas, setPersonas] = useState<Persona[]>([]);
  const [characters, setCharacters] = useState<Character[]>([]);
  const [newTitle, setNewTitle] = useState<string>("");
  const [newMode, setNewMode] = useState<RoomMode>("direct");
  const [newPersonaId, setNewPersonaId] = useState<string>("");
  const [newCharacterId, setNewCharacterId] = useState<string>("");
  const [newCharacterIds, setNewCharacterIds] = useState<string[]>([]);
  const [newMaxTurns, setNewMaxTurns] = useState<number>(3);
  const [newWorkDir, setNewWorkDir] = useState<string>("");
  const [inspectedMemberId, setInspectedMemberId] = useState<string>("");

  const [editOpen, setEditOpen] = useState<boolean>(false);
  const [editRoomTarget, setEditRoomTarget] = useState<{
    id: string;
    version: number;
    mode: RoomMode;
    directChatModel?: string;
    directMemoryModel?: string;
    directACPMode?: string;
  } | null>(null);
  const [editTitle, setEditTitle] = useState<string>("");
  const [editWorkDir, setEditWorkDir] = useState<string>("");
  const [editApprovalOverride, setEditApprovalOverride] = useState<"" | ApprovalMode>("");
  const [editCharacterIds, setEditCharacterIds] = useState<string[]>([]);
  const [editMaxTurns, setEditMaxTurns] = useState<number>(3);
  const [models, setModels] = useState<ModelInfo[]>([]);
  const [providers, setProviders] = useState<ProviderSummary[]>([]);
  const [defaultRoles, setDefaultRoles] = useState<LLMRolesConfig>({});
  const [decisionModels, setDecisionModels] = useState<DecisionModelInfo[]>([]);
  const [editChatModel, setEditChatModel] = useState<string>("");
  const [editChatProviderFilter, setEditChatProviderFilter] = useState("");
  const [editChatReasoning, setEditChatReasoning] = useState<string>("");
  const [editACPMode, setEditACPMode] = useState("");
  const [editMemoryModel, setEditMemoryModel] = useState<string>("");
  const [editMemoryReasoning, setEditMemoryReasoning] = useState<string>("");
  const [editDecisionModel, setEditDecisionModel] = useState<string>("");

  const timelineEndRef = useRef<HTMLDivElement | null>(null);
  const mobileTimelineRef = useRef<HTMLDivElement | null>(null);
  const panelToggleRef = useRef<HTMLButtonElement | null>(null);
  const roomLoadSeqRef = useRef(0);
  const pendingInteractionVersionRef = useRef(0);
  const editLoadSeqRef = useRef(0);
  const selectedRoomIdRef = useRef(selectedRoomId);
  selectedRoomIdRef.current = selectedRoomId;

  const loadRooms = useCallback(async () => {
    try {
      const res = await client.listRooms();
      setRooms(res.items);
      setSelectedRoomId((prev) => {
        if (prev && res.items.some((r) => r.room.id === prev)) return prev;
        return mobile ? "" : (res.items[0]?.room.id ?? "");
      });
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to load rooms");
    }
  }, [client, mobile]);

  useEffect(() => {
    if (mobile && !selectedRoomId) {
      setMobileView("list");
      setMobileInspectorOpen(false);
    }
  }, [mobile, selectedRoomId]);

  const loadRoomState = useCallback(
    async (roomId: string) => {
      if (selectedRoomIdRef.current !== roomId) return;
      const seq = ++roomLoadSeqRef.current;
      const pendingVersion = pendingInteractionVersionRef.current;
      if (!roomId) {
        setDetail(null);
        setMessages([]);
        setMemories(null);
        setRoomUsage(null);
        setToolInvocations([]);
        setLiveThinking(null);
        setPendingApprovals([]);
        setPendingQuestions([]);
        return;
      }
      try {
        const roomState = Promise.all([
          client.getRoom(roomId),
          client.listMessages(roomId, { limit: 100 }),
          client.getRoomMemories(roomId),
        ]).then(([d, m, mem]) => {
          if (seq !== roomLoadSeqRef.current || selectedRoomIdRef.current !== roomId) return;
          setDetail(d);
          setMessages(m.items);
          setNextBeforeSeq(m.next_before_seq);
          setMemories(mem);
          setToolInvocations(
            mergeToolInvocations(m.tool_invocations ?? [], d.active_tool_invocations ?? []),
          );
          // A room snapshot may arrive after a stream event changed the pending cards.
          if (pendingVersion === pendingInteractionVersionRef.current) {
            setPendingApprovals(d.pending_approvals ?? []);
            setPendingQuestions(d.pending_questions ?? []);
          }
        });
        const [, usage] = await Promise.all([
          roomState,
          client.getRoomUsage(roomId).catch(() => null),
        ]);
        if (seq === roomLoadSeqRef.current && selectedRoomIdRef.current === roomId) {
          setRoomUsage(usage);
        }
      } catch (err) {
        if (seq !== roomLoadSeqRef.current || selectedRoomIdRef.current !== roomId) return;
        setErrorMsg(err instanceof Error ? err.message : "Failed to load room");
      }
    },
    [client],
  );

  useEffect(() => {
    void loadRooms();
  }, [loadRooms]);

  useEffect(() => {
    setStreaming(null);
    setLiveThinking(null);
    setActorPhase("");
    setToolInvocations([]);
    setPendingApprovals([]);
    setPendingQuestions([]);
    setInspectedMemberId("");
    setMobileInspectorOpen(false);
    setRoomUsage(null);
    setCompactionNotice("");
    void loadRoomState(selectedRoomId);
  }, [selectedRoomId, loadRoomState]);

  const membersRef = useRef(detail?.members ?? []);
  membersRef.current = detail?.members ?? [];

  useEffect(() => {
    if (!selectedRoomId) return;
    const unsubscribe = subscribeRoomStream(selectedRoomId, {
      onConnect: () => {
        void loadRoomState(selectedRoomId);
        setWorkspaceRevision((version) => version + 1);
      },
      onEvent: (ev) => {
        if (selectedRoomIdRef.current !== selectedRoomId) return;
        const payload = (ev.data ?? {}) as Record<string, unknown>;
        switch (ev.event) {
          case "turn.started": {
            const turnId = String(payload.turn_id ?? "");
            pendingInteractionVersionRef.current++;
            setPendingApprovals((prev) => prev.filter((inv) => inv.turn_id === turnId));
            setPendingQuestions((prev) => prev.filter((q) => q.turn_id === turnId));
            setActorPhase("starting");
            setDetail((prev) => (prev ? { ...prev, active_turn: true } : prev));
            void client.listMessages(selectedRoomId, { limit: 100 }).then((res) => {
              setMessages(res.items);
              setNextBeforeSeq(res.next_before_seq);
              if (res.tool_invocations) {
                setToolInvocations((prev) =>
                  mergeToolInvocations(prev, res.tool_invocations ?? []),
                );
              }
            });
            break;
          }
          case "actor.status": {
            const phase = typeof payload.phase === "string" ? payload.phase : "";
            setActorPhase(phase);
            break;
          }
          case "thinking.delta": {
            const turnId = String(payload.turn_id ?? "");
            const actorId = String(payload.actor_id ?? "");
            const actorName =
              typeof payload.actor_name === "string" && payload.actor_name
                ? payload.actor_name
                : (membersRef.current.find((m) => m.character_id === actorId)?.character_snapshot
                    .name ?? "Character");
            const delta = String(payload.delta ?? "");
            const promotedFrom =
              typeof payload.promoted_from_message_id === "string"
                ? payload.promoted_from_message_id
                : "";
            if (promotedFrom) {
              setStreaming((prev) => (prev?.messageId === promotedFrom ? null : prev));
            }
            if (!delta) break;
            setLiveThinking((prev) => {
              if (prev && prev.turnId === turnId && prev.actorId === actorId) {
                const sep =
                  promotedFrom && prev.content.trim() && !prev.content.endsWith("\n")
                    ? "\n\n"
                    : "";
                return { ...prev, content: prev.content + sep + delta };
              }
              return { turnId, actorId, actorName, content: delta };
            });
            break;
          }
          case "bubble.delta": {
            const messageId = String(payload.message_id ?? "");
            const actorId = String(payload.actor_id ?? "");
            const delta = String(payload.delta ?? "");
            if (!messageId || !delta) break;
            setStreaming((prev) => {
              if (prev && prev.messageId === messageId) {
                return { ...prev, content: prev.content + delta };
              }
              return {
                messageId,
                actorId,
                actorName:
                  membersRef.current.find((m) => m.character_id === actorId)?.character_snapshot
                    .name ?? "Character",
                content: delta,
              };
            });
            break;
          }
          case "bubble.completed": {
            const msg = payload.message as MessageBubble | undefined;
            if (!msg?.id) break;
            setStreaming((prev) => (prev?.messageId === msg.id ? null : prev));
            setLiveThinking((prev) =>
              prev && prev.turnId === msg.turn_id && prev.actorId === msg.author_id ? null : prev,
            );
            setMessages((prev) =>
              prev.some((existing) => existing.id === msg.id) ? prev : [...prev, msg],
            );
            break;
          }
          case "tool.started": {
            const invId = String(payload.invocation_id ?? "");
            const actorId = String(payload.actor_id ?? "");
            if (actorId) {
              setStreaming((prev) => (prev?.actorId === actorId ? null : prev));
            }
            if (!invId) break;
            setToolInvocations((prev) => {
              if (prev.some((i) => i.id === invId)) return prev;
              return mergeToolInvocations(prev, [
                {
                  id: invId,
                  turn_id: String(payload.turn_id ?? ""),
                  room_id: selectedRoomId,
                  actor_id: actorId,
                  call_id: "",
                  tool_name: String(payload.tool_name ?? "tool"),
                  tool_source: "builtin",
                  args_json: "{}",
                  gate_mode: (payload.gate_mode as ToolInvocation["gate_mode"]) ?? "auto-detection",
                  status: "running",
                  created_at: Date.now(),
                  updated_at: Date.now(),
                },
              ]);
            });
            break;
          }
          case "tool.progress": {
            const invId = String(payload.invocation_id ?? "");
            const msg = String(payload.message ?? "");
            if (!invId || !msg) break;
            setToolInvocations((prev) =>
              prev.map((i) => (i.id === invId ? { ...i, result_summary: msg } : i)),
            );
            break;
          }
          case "tool.completed": {
            const inv = payload.invocation as ToolInvocation | undefined;
            if (!inv?.id) break;
            setToolInvocations((prev) => mergeToolInvocations(prev, [inv]));
            setWorkspaceRevision((version) => version + 1);
            break;
          }
          case "actor.goals_updated":
          case "room.compacted": {
            void loadRoomState(selectedRoomId);
            break;
          }
          case "approval.required": {
            const inv = payload.invocation as ToolInvocation | undefined;
            if (!inv?.id) break;
            pendingInteractionVersionRef.current++;
            setActorPhase("awaiting_approval");
            setDetail((prev) => (prev ? { ...prev, active_turn: false } : prev));
            setPendingApprovals((prev) =>
              prev.some((i) => i.id === inv.id) ? prev : [...prev, inv],
            );
            break;
          }
          case "approval.resolved": {
            const invId = String(payload.invocation_id ?? "");
            pendingInteractionVersionRef.current++;
            setPendingApprovals((prev) => prev.filter((i) => i.id !== invId));
            setActorPhase("resuming");
            break;
          }
          case "question.required": {
            const q = payload.question as UserQuestion | undefined;
            if (!q?.id) break;
            pendingInteractionVersionRef.current++;
            setActorPhase("awaiting_user");
            setDetail((prev) => (prev ? { ...prev, active_turn: false } : prev));
            setPendingQuestions((prev) =>
              prev.some((existing) => existing.id === q.id) ? prev : [...prev, q],
            );
            break;
          }
          case "question.resolved": {
            const qId = String(payload.question_id ?? "");
            pendingInteractionVersionRef.current++;
            setPendingQuestions((prev) => prev.filter((q) => q.id !== qId));
            setActorPhase("resuming");
            break;
          }
          case "turn.intercepted": {
            setStreaming(null);
            setLiveThinking(null);
            break;
          }
          case "turn.completed":
          case "turn.failed": {
            setWorkspaceRevision((version) => version + 1);
            setStreaming(null);
            setLiveThinking(null);
            setActorPhase("");
            void loadRoomState(selectedRoomId);
            break;
          }
        }
      },
    });
    return unsubscribe;
  }, [selectedRoomId, client, loadRoomState]);

  useEffect(() => {
    const container =
      mobileTimelineRef.current ??
      (timelineEndRef.current?.closest("[data-radix-scroll-area-viewport]") as HTMLElement | null);
    if (container) {
      container.scrollTo({ top: container.scrollHeight, behavior: "smooth" });
    }
  }, [
    selectedRoomId,
    mobileView,
    messages.length,
    streaming?.content,
    liveThinking?.content,
    toolInvocations.length,
    pendingApprovals.length,
    pendingQuestions.length,
  ]);

  const openCreateDialog = async () => {
    setErrorMsg("");
    try {
      const [pRes, cRes] = await Promise.all([client.listPersonas(), client.listCharacters()]);
      setPersonas(pRes.items);
      setCharacters(cRes.items);
      const defPersona = pRes.items.find((p) => p.is_default) ?? pRes.items[0];
      setNewMode("direct");
      setNewPersonaId(defPersona?.id ?? "");
      setNewCharacterId(cRes.items[0]?.id ?? "");
      setNewCharacterIds(cRes.items.slice(0, 2).map((c) => c.id));
      setNewMaxTurns(3);
      setNewWorkDir("");
      setNewTitle(cRes.items[0] ? `${cRes.items[0].name}` : "New Chat");
      setCreateOpen(true);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to load personas/characters");
    }
  };

  const toggleGroupCharacter = (charId: string) => {
    setNewCharacterIds((prev) =>
      prev.includes(charId) ? prev.filter((id) => id !== charId) : [...prev, charId],
    );
  };

  const handleCreateRoom = async () => {
    const selectedIds = newMode === "group" ? newCharacterIds : newCharacterId ? [newCharacterId] : [];
    if (!newTitle.trim() || !newPersonaId || selectedIds.length === 0) {
      setErrorMsg("Room title, persona, and at least one character are required.");
      return;
    }
    try {
      const created = await client.createRoom({
        title: newTitle.trim(),
        mode: newMode,
        persona_id: newPersonaId,
        character_ids: selectedIds,
        max_turns_per_input: newMode === "group" ? Math.max(1, Math.min(20, newMaxTurns || 3)) : undefined,
        work_dir: newWorkDir.trim() || undefined,
      });
      setCreateOpen(false);
      await loadRooms();
      setSelectedRoomId(created.room.id);
      if (mobile) {
        setMobileView("chat");
      }
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to create room");
    }
  };

  const openEditDialog = async () => {
    if (!detail) return;
    const snapDetail = detail;
    const seq = ++editLoadSeqRef.current;
    setErrorMsg("");
    try {
      const [cRes, mRes, dRes] = await Promise.all([
        client.listCharacters(),
        client.listModels(),
        client.listDecisionModels(),
      ]);
      if (seq !== editLoadSeqRef.current) return;
      const directPrefs =
        snapDetail.room.mode === "direct"
          ? snapDetail.members.find((m) => m.active)?.character_snapshot.model_prefs
          : undefined;
      const chatModel = snapDetail.room.model_overrides?.chat_model ?? "";
      const catalogProviders = mRes.providers ?? [];
      const chatProvider = findProviderForModel(chatModel, catalogProviders);
      setCharacters(cRes.items);
      setModels(mRes.models);
      setProviders(catalogProviders);
      setDefaultRoles(mRes.default_roles ?? {});
      setDecisionModels(dRes.models);
      setEditRoomTarget({
        id: snapDetail.room.id,
        version: snapDetail.room.version,
        mode: snapDetail.room.mode,
        directChatModel: directPrefs?.chat_model,
        directMemoryModel: directPrefs?.memory_model,
        directACPMode: directPrefs?.acp_mode,
      });
      setEditTitle(snapDetail.room.title);
      setEditWorkDir(snapDetail.room.work_dir ?? "");
      setEditApprovalOverride(snapDetail.room.approval_mode_override ?? "");
      setEditCharacterIds(snapDetail.members.filter((m) => m.active).map((m) => m.character_id));
      setEditMaxTurns(snapDetail.room.max_turns_per_input || 3);
      setEditChatModel(chatModel);
      setEditChatProviderFilter(chatProvider?.enabled ? chatProvider.prefix : "");
      setEditChatReasoning(snapDetail.room.model_overrides?.reasoning_effort ?? "");
      setEditACPMode(snapDetail.room.model_overrides?.acp_mode ?? "");
      setEditMemoryModel(snapDetail.room.model_overrides?.memory_model ?? "");
      setEditMemoryReasoning(snapDetail.room.model_overrides?.memory_reasoning_effort ?? "");
      setEditDecisionModel(snapDetail.room.model_overrides?.decision_model ?? "");
      setEditOpen(true);
    } catch (err) {
      if (seq !== editLoadSeqRef.current) return;
      setErrorMsg(err instanceof Error ? err.message : "Failed to load room settings");
    }
  };

  const changeEditChatModel = (modelId: string) => {
    setEditChatModel(modelId);
    const nextEffectiveChatModel =
      modelId || editRoomTarget?.directChatModel || defaultRoles.chat_model || "";
    setEditChatReasoning((cur) => reconcileReasoningEffort(nextEffectiveChatModel, cur, models));
    if (!isACPModel(nextEffectiveChatModel, models, providers)) setEditACPMode("");
  };

  const toggleEditCharacter = (charId: string) => {
    setEditCharacterIds((prev) =>
      prev.includes(charId) ? prev.filter((id) => id !== charId) : [...prev, charId],
    );
  };

  const handleSaveRoomSettings = async () => {
    if (!editRoomTarget || !editTitle.trim()) return;
    if (editRoomTarget.mode === "group" && editCharacterIds.length === 0) {
      setErrorMsg("Group rooms require at least one active character.");
      return;
    }
    const hasModelOverrides =
      editChatModel ||
      editChatReasoning ||
      editACPMode ||
      editMemoryModel ||
      editMemoryReasoning ||
      editDecisionModel;
    const modelOverrides = hasModelOverrides
      ? {
          ...(editChatModel ? { chat_model: editChatModel } : {}),
          ...(editChatReasoning ? { reasoning_effort: editChatReasoning } : {}),
          ...(editACPMode ? { acp_mode: editACPMode } : {}),
          ...(editMemoryModel ? { memory_model: editMemoryModel } : {}),
          ...(editMemoryReasoning ? { memory_reasoning_effort: editMemoryReasoning } : {}),
          ...(editDecisionModel ? { decision_model: editDecisionModel } : {}),
        }
      : {};
    try {
      await client.patchRoom(editRoomTarget.id, {
        expected_version: editRoomTarget.version,
        title: editTitle.trim(),
        work_dir: editWorkDir.trim(),
        ...(editApprovalOverride ? { approval_mode_override: editApprovalOverride } : {}),
        model_overrides: modelOverrides,
        ...(editRoomTarget.mode === "group"
          ? {
              character_ids: editCharacterIds,
              max_turns_per_input: Math.max(1, Math.min(20, editMaxTurns || 3)),
            }
          : {}),
      });
      setEditOpen(false);
      await loadRooms();
      if (selectedRoomId === editRoomTarget.id) {
        await loadRoomState(editRoomTarget.id);
      }
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to update room");
    }
  };

  const handleCompactRoom = async () => {
    const roomId = selectedRoomId;
    if (!roomId || detail?.room.id !== roomId || detail.active_turn || compacting) return;

    setCompacting(true);
    setCompactionNotice("");
    setErrorMsg("");
    try {
      const { results } = await client.compactRoom(roomId);
      if (selectedRoomIdRef.current !== roomId) return;

      const compacted = results.some((result) => result.compacted);
      const errors = results.flatMap(({ character_name, error }) =>
        error ? [`${character_name}: ${error}`] : [],
      );
      if (errors.length > 0) setErrorMsg(errors.join("; "));
      if (compacted) {
        setCompactionNotice("Room context compacted.");
      } else if (errors.length === 0) {
        setCompactionNotice("No room context needed compaction.");
      }
      void loadRoomState(roomId);
    } catch (err) {
      if (selectedRoomIdRef.current === roomId) {
        setErrorMsg(err instanceof Error ? err.message : "Failed to compact room context");
      }
    } finally {
      setCompacting(false);
    }
  };

  const handleDeleteRoom = async (roomId: string) => {
    try {
      await client.deleteRoom(roomId);
      setDeleteConfirmRoom(null);
      if (selectedRoomId === roomId) {
        setSelectedRoomId("");
        if (mobile) {
          setMobileView("list");
        }
      }
      await loadRooms();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to delete room");
    }
  };

  const handleLoadOlder = async () => {
    if (!selectedRoomId || !nextBeforeSeq) return;
    try {
      const older = await client.listMessages(selectedRoomId, {
        before_seq: nextBeforeSeq,
        limit: 50,
      });
      setMessages((prev) => {
        const seen = new Set(prev.map((m) => m.id));
        return [...older.items.filter((m) => !seen.has(m.id)), ...prev];
      });
      if (older.tool_invocations?.length) {
        setToolInvocations((prev) => mergeToolInvocations(prev, older.tool_invocations ?? []));
      }
      setNextBeforeSeq(older.next_before_seq);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to load older messages");
    }
  };

  const handleSendOrCutIn = async () => {
    const trimmed = composerText.trim();
    if (!selectedRoomId || !trimmed || busySubmit) return;
    setErrorMsg("");
    setBusySubmit(true);
    try {
      if (detail?.active_turn) {
        await client.interceptTurn(selectedRoomId, trimmed);
      } else {
        await client.submitTurn(selectedRoomId, {
          request_id: createRequestId(),
          text: trimmed,
        });
      }
      setComposerText("");
    } catch (err) {
      if (err instanceof QAPIError) {
        setErrorMsg(`${err.code}: ${err.message}`);
      } else {
        setErrorMsg(err instanceof Error ? err.message : "Failed to submit");
      }
    } finally {
      setBusySubmit(false);
    }
  };

  const handleStop = async () => {
    if (!selectedRoomId) return;
    try {
      await client.interceptTurn(selectedRoomId, "");
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to stop turn");
    }
  };

  const handleRetry = async (turnId: string) => {
    if (!selectedRoomId) return;
    setErrorMsg("");
    try {
      await client.retryTurn(selectedRoomId, turnId);
      setDetail((prev) => (prev ? { ...prev, active_turn: true } : prev));
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to retry turn");
    }
  };

  const handleResolveApproval = async (
    invocationId: string,
    decision: "approve" | "reject",
    reason: string,
  ) => {
    if (!selectedRoomId) return;
    setErrorMsg("");
    try {
      await client.resolveApproval(selectedRoomId, invocationId, decision, reason);
      if (selectedRoomIdRef.current !== selectedRoomId) return;
      pendingInteractionVersionRef.current++;
      setPendingApprovals((prev) => prev.filter((i) => i.id !== invocationId));
      setDetail((prev) => (prev ? { ...prev, active_turn: true } : prev));
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to resolve approval");
    }
  };

  const handleAnswerQuestion = async (questionId: string, answerText: string) => {
    if (!selectedRoomId) return;
    setErrorMsg("");
    try {
      await client.resolveQuestion(selectedRoomId, questionId, answerText);
      if (selectedRoomIdRef.current !== selectedRoomId) return;
      pendingInteractionVersionRef.current++;
      setPendingQuestions((prev) => prev.filter((q) => q.id !== questionId));
      setDetail((prev) => (prev ? { ...prev, active_turn: true } : prev));
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to submit answer");
    }
  };

  const onComposerKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing) return;
    if (e.key === "Enter" && !e.shiftKey) {
      const isCoarse =
        typeof window !== "undefined" && window.matchMedia?.("(pointer: coarse)").matches;
      if (isCoarse) return;
      e.preventDefault();
      void handleSendOrCutIn();
    }
  };

  const activeTurn = detail?.active_turn ?? false;
  const latestTurn = detail?.turns[0];
  const activeTurnId =
    activeTurn ||
    latestTurn?.status === "running" ||
    latestTurn?.status === "awaiting_approval" ||
    latestTurn?.status === "awaiting_user"
      ? latestTurn?.id
      : undefined;
  const timelineActivity = detail
    ? groupTimelineActivity(messages, detail.members, toolInvocations, activeTurnId)
    : { byMessageId: {}, liveInvocations: [] };
  const failedTurn =
    !activeTurn && latestTurn && (latestTurn.status === "failed" || latestTurn.status === "cancelled")
      ? latestTurn
      : null;
  const activeMembers = detail?.members.filter((m) => m.active) ?? [];
  const avatarByCharacterId = new Map(
    detail?.members.map((m) => [m.character_id, m.character_snapshot.avatar_artifact_id]),
  );
  const getMediaUrl = (id: string) => client.mediaUrl(id);
  const liveActivityActorId = liveThinking?.actorId ?? timelineActivity.liveInvocations[0]?.actor_id;
  const liveActivityActorName =
    liveThinking?.actorName ??
    detail?.members.find((m) => m.character_id === liveActivityActorId)?.character_snapshot.name ??
    "Character";
  const primaryMember =
    detail?.members.find((m) => m.character_id === inspectedMemberId) ??
    activeMembers[0] ??
    detail?.members[0];

  const renderTimelineContent = () => (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-3">
      {nextBeforeSeq && (
        <div className="flex justify-center pb-2">
          <Button variant="outline" size="sm" onClick={() => void handleLoadOlder()}>
            Load earlier messages
          </Button>
        </div>
      )}

      {messages.map((msg) => {
        if (msg.role === "system") {
          return (
            <div key={msg.id} className="my-1 flex w-full justify-center px-4">
              <p className="max-w-[85%] whitespace-pre-wrap break-words text-center text-xs italic leading-relaxed text-muted-foreground/85">
                {msg.content}
              </p>
            </div>
          );
        }
        const isUser = msg.role === "user";
        const msgActivity = timelineActivity.byMessageId[msg.id];
        return (
          <div
            key={msg.id}
            className={cn("flex w-full gap-2", mobile ? "gap-2" : "gap-2.5", isUser ? "justify-end" : "justify-start")}
          >
            {!isUser && (
              <CharacterAvatar
                name={msg.author_name}
                avatarArtifactId={avatarByCharacterId.get(msg.author_id)}
                mediaUrl={getMediaUrl}
                size={mobile ? "sm" : "md"}
                className="mt-1"
              />
            )}
            <div
              className={cn(
                "flex min-w-0 flex-col gap-1.5",
                mobile ? "max-w-[84%]" : "max-w-[78%]",
                isUser ? "items-end" : "items-start",
              )}
            >
              {!isUser &&
                msgActivity &&
                (msgActivity.thinking || msgActivity.invocations.length > 0) && (
                  <TurnActivityDisclosure
                    thinking={msgActivity.thinking}
                    invocations={msgActivity.invocations}
                    onOpenArtifact={(id) => setOpenArtifactId(id)}
                  />
                )}
              <div
                className={cn(
                  "w-full rounded-2xl px-3.5 py-2.5 text-sm shadow-xs sm:px-4",
                  isUser
                    ? "bg-primary text-primary-foreground rounded-br-sm"
                    : "border border-border bg-card text-card-foreground rounded-bl-sm",
                )}
              >
                <div
                  className={cn(
                    "mb-1 flex items-center gap-2 text-[11px]",
                    isUser ? "text-primary-foreground/80" : "text-muted-foreground",
                  )}
                >
                  <span className="font-medium">{msg.author_name}</span>
                  <span>
                    {new Date(msg.created_at).toLocaleTimeString([], {
                      hour: "2-digit",
                      minute: "2-digit",
                    })}
                  </span>
                </div>
                <MarkdownContent content={msg.content} tone={isUser ? "inverted" : "default"} />
              </div>
            </div>
            {isUser && (
              <CharacterAvatar
                name={msg.author_name}
                avatarArtifactId={detail?.room.persona_snapshot.avatar_artifact_id}
                mediaUrl={getMediaUrl}
                fallbackIcon="user"
                size={mobile ? "sm" : "md"}
                className="mt-1"
              />
            )}
          </div>
        );
      })}

      {(Boolean(liveThinking?.content.trim()) || timelineActivity.liveInvocations.length > 0) && (
        <div className="flex w-full justify-start gap-2.5">
          <CharacterAvatar
            name={liveActivityActorName}
            avatarArtifactId={
              liveActivityActorId ? avatarByCharacterId.get(liveActivityActorId) : undefined
            }
            mediaUrl={getMediaUrl}
            size={mobile ? "sm" : "md"}
            className="mt-1"
          />
          <div className={cn("min-w-0 flex-1", mobile ? "max-w-[84%]" : "max-w-[78%]")}>
            <TurnActivityDisclosure
              thinking={liveThinking?.content}
              invocations={timelineActivity.liveInvocations}
              isLive={activeTurn}
              onOpenArtifact={(id) => setOpenArtifactId(id)}
            />
          </div>
        </div>
      )}

      {pendingApprovals.map((inv) => (
        <ApprovalRequestCard
          key={inv.id}
          invocation={inv}
          onResolve={handleResolveApproval}
        />
      ))}

      {pendingQuestions.map((q) => (
        <UserQuestionCard key={q.id} question={q} onAnswer={handleAnswerQuestion} />
      ))}

      {streaming && (
        <div className="flex w-full justify-start gap-2.5">
          <CharacterAvatar
            name={streaming.actorName}
            avatarArtifactId={avatarByCharacterId.get(streaming.actorId)}
            mediaUrl={getMediaUrl}
            size={mobile ? "sm" : "md"}
            className="mt-1"
          />
          <div
            className={cn(
              "min-w-0 rounded-2xl rounded-bl-sm border border-primary/40 bg-card px-3.5 py-2.5 text-sm shadow-xs sm:px-4",
              mobile ? "max-w-[84%]" : "max-w-[78%]",
            )}
          >
            <div className="mb-1 flex items-center gap-2 text-[11px] text-muted-foreground">
              <span className="font-medium">{streaming.actorName}</span>
              <span>streaming…</span>
            </div>
            <MarkdownContent content={streaming.content} tone="default" />
          </div>
        </div>
      )}

      {failedTurn && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/8 px-4 py-2.5 text-xs">
          <div className="flex min-w-0 items-center gap-2">
            <AlertTriangle className="h-4 w-4 shrink-0 text-destructive" />
            <span className="break-words">
              Turn {failedTurn.status}: {failedTurn.error_message || failedTurn.error_code}
            </span>
          </div>
          <Button size="sm" variant="outline" onClick={() => void handleRetry(failedTurn.id)}>
            <RotateCcw className="h-3.5 w-3.5" />
            Retry
          </Button>
        </div>
      )}
      <div ref={timelineEndRef} />
    </div>
  );

  const renderComposer = () => (
    <div
      className={cn(
        "shrink-0 border-t border-border bg-card/50",
        mobile
          ? "px-3 pt-2.5 pb-[calc(0.625rem+env(safe-area-inset-bottom))]"
          : "px-5 py-3 bg-card/40",
      )}
    >
      <div className="mx-auto flex max-w-3xl items-end gap-2">
        <Textarea
          value={composerText}
          onChange={(e) => setComposerText(e.target.value)}
          onKeyDown={onComposerKeyDown}
          placeholder={
            activeTurn
              ? "Type to cut in mid-turn, or press Stop to cancel…"
              : mobile
                ? "Write a message…"
                : "Write a message to chat… (Enter to send, Shift+Enter for newline)"
          }
          className={cn(
            "bg-background",
            mobile
              ? "min-h-[44px] max-h-36 resize-none text-base"
              : "min-h-[52px] max-h-40 resize-y",
          )}
        />
        {activeTurn ? (
          <div className="flex flex-col gap-1.5 shrink-0">
            <Button
              size="sm"
              disabled={!composerText.trim() || busySubmit}
              onClick={() => void handleSendOrCutIn()}
            >
              <Zap className="h-3.5 w-3.5" />
              Cut-in
            </Button>
            <Button size="sm" variant="destructive" onClick={() => void handleStop()}>
              <Square className="h-3.5 w-3.5" />
              Stop
            </Button>
          </div>
        ) : (
          <Button
            className="shrink-0"
            disabled={!composerText.trim() || busySubmit}
            onClick={() => void handleSendOrCutIn()}
          >
            <Send className="h-4 w-4" />
            Send
          </Button>
        )}
      </div>
    </div>
  );

  const renderErrorBanner = (marginClass = "mx-5 mt-3") =>
    errorMsg ? (
      <div
        className={cn(
          marginClass,
          "flex items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3.5 py-2 text-xs text-destructive",
        )}
      >
        <span className="min-w-0 break-words">{errorMsg}</span>
        <button
          type="button"
          className="shrink-0 underline cursor-pointer"
          onClick={() => setErrorMsg("")}
        >
          Dismiss
        </button>
      </div>
    ) : null;

  const renderCompactionNotice = (marginClass: string) =>
    compactionNotice && (
      <p role="status" className={cn(marginClass, "text-xs text-muted-foreground")}>
        {compactionNotice}
      </p>
    );

  const renderDialogs = () => (
    <>
      {/* New Direct or Group Room Dialog */}
      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Create Character Room</DialogTitle>
            <DialogDescription>
              Bind a user persona and one or more characters for a 1:1 or group chat session.
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <div className="space-y-1.5">
              <Label>Room Mode</Label>
              <div className="grid grid-cols-2 gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant={newMode === "direct" ? "default" : "outline"}
                  onClick={() => setNewMode("direct")}
                >
                  Direct (1:1)
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant={newMode === "group" ? "default" : "outline"}
                  onClick={() => setNewMode("group")}
                >
                  Group (Multi-Actor)
                </Button>
              </div>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="room-title">Room Title</Label>
              <Input
                id="room-title"
                value={newTitle}
                onChange={(e) => setNewTitle(e.target.value)}
                placeholder={newMode === "group" ? "Briefing Room" : "Late Night Cafe"}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="room-workdir">Working Directory (optional)</Label>
              <div className="flex items-center gap-2">
                <Input
                  id="room-workdir"
                  className="min-w-0 flex-1 font-mono text-xs"
                  value={newWorkDir}
                  onChange={(e) => setNewWorkDir(e.target.value)}
                  placeholder="Optional default folder, e.g. C:\Users\...\project or ~/notes"
                />
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="shrink-0"
                  onClick={() => setDirPickerTarget("create")}
                >
                  <FolderOpen className="h-3.5 w-3.5" />
                  Browse
                </Button>
                {newWorkDir.trim() && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    className="h-8 w-8 shrink-0"
                    title="Clear working directory"
                    aria-label="Clear working directory"
                    onClick={() => setNewWorkDir("")}
                  >
                    <X className="h-3.5 w-3.5" />
                  </Button>
                )}
              </div>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="room-persona">User Persona</Label>
              <select
                id="room-persona"
                className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                value={newPersonaId}
                onChange={(e) => setNewPersonaId(e.target.value)}
              >
                {personas.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
              </select>
            </div>
            {newMode === "direct" ? (
              <div className="space-y-1.5">
                <Label htmlFor="room-character">Character</Label>
                <select
                  id="room-character"
                  className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                  value={newCharacterId}
                  onChange={(e) => setNewCharacterId(e.target.value)}
                >
                  {characters.map((c) => (
                    <option key={c.id} value={c.id}>
                      {formatCharacterName(c)}
                    </option>
                  ))}
                </select>
              </div>
            ) : (
              <>
                <div className="space-y-1.5">
                  <Label>Characters ({newCharacterIds.length} selected)</Label>
                  <div className="max-h-36 overflow-y-auto rounded-md border border-input bg-background p-2 space-y-1.5">
                    {characters.map((c) => {
                      const checked = newCharacterIds.includes(c.id);
                      return (
                        <label
                          key={c.id}
                          className="flex items-center gap-2 text-sm cursor-pointer select-none"
                        >
                          <input
                            type="checkbox"
                            checked={checked}
                            onChange={() => toggleGroupCharacter(c.id)}
                          />
                          <span>{formatCharacterName(c)}</span>
                        </label>
                      );
                    })}
                  </div>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="room-max-turns">Max Character Turns per Input</Label>
                  <Input
                    id="room-max-turns"
                    type="number"
                    min={1}
                    max={20}
                    value={newMaxTurns}
                    onChange={(e) => setNewMaxTurns(Number(e.target.value) || 3)}
                  />
                </div>
              </>
            )}
            {errorMsg && (
              <div className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
                {errorMsg}
              </div>
            )}
            <div className="flex justify-end gap-2 pt-2">
              <Button variant="outline" onClick={() => setCreateOpen(false)}>
                Cancel
              </Button>
              <Button
                disabled={
                  !newTitle.trim() ||
                  !newPersonaId ||
                  (newMode === "direct" ? !newCharacterId : newCharacterIds.length === 0)
                }
                onClick={() => void handleCreateRoom()}
              >
                Create Room
              </Button>
            </div>
          </div>
        </DialogContent>
      </Dialog>

      {/* Room Settings Dialog */}
      <Dialog open={editOpen} onOpenChange={setEditOpen}>
        <DialogContent className="sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>Room Settings</DialogTitle>
            <DialogDescription>
              Update the title, working directory, approval policy, and model settings.
            </DialogDescription>
          </DialogHeader>
          {(() => {
            const effectiveRoomChatModel =
              editChatModel || editRoomTarget?.directChatModel || defaultRoles.chat_model || "";
            const chatACP = findDiscoveredModel(effectiveRoomChatModel, models)?.capabilities?.acp;
            const directACPMode = editRoomTarget?.directACPMode;
            const inheritedACPModeLabel = directACPMode
              ? `Inherit character mode (${directACPMode})`
              : chatACP?.default_mode
                ? `Inherit provider default (${chatACP.default_mode})`
                : "Inherit provider default";
            const effectiveRoomMemoryModel =
              editMemoryModel ||
              editRoomTarget?.directMemoryModel ||
              defaultRoles.memory_model ||
              effectiveRoomChatModel;
            const llmOptions = models.map((m) => ({
              id: m.id,
              label: m.owned_by ? `${m.id} (${m.owned_by})` : m.id,
            }));
            const enabledProviders = providers.filter((provider) => provider.enabled);
            return (
              <div className="space-y-3">
                <div className="space-y-1.5">
                  <Label htmlFor="edit-room-title">Room Title</Label>
                  <Input
                    id="edit-room-title"
                    value={editTitle}
                    onChange={(e) => setEditTitle(e.target.value)}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="edit-room-workdir">Working Directory (optional)</Label>
                  <div className="flex items-center gap-2">
                    <Input
                      id="edit-room-workdir"
                      className="min-w-0 flex-1 font-mono text-xs"
                      value={editWorkDir}
                      onChange={(e) => setEditWorkDir(e.target.value)}
                      placeholder="Optional default folder, e.g. C:\Users\...\project or ~/notes"
                    />
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      className="shrink-0"
                      onClick={() => setDirPickerTarget("edit")}
                    >
                      <FolderOpen className="h-3.5 w-3.5" />
                      Browse
                    </Button>
                    {editWorkDir.trim() && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="h-8 w-8 shrink-0"
                        title="Clear working directory"
                        aria-label="Clear working directory"
                        onClick={() => setEditWorkDir("")}
                      >
                        <X className="h-3.5 w-3.5" />
                      </Button>
                    )}
                  </div>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="edit-room-approval">Approval Mode Override</Label>
                  <select
                    id="edit-room-approval"
                    className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                    value={editApprovalOverride}
                    onChange={(e) => setEditApprovalOverride(e.target.value as "" | ApprovalMode)}
                  >
                    <option value="">Inherit Global / Character Policy</option>
                    <option value="bypass">bypass</option>
                    <option value="auto-detection">auto-detection</option>
                    <option value="request">request</option>
                  </select>
                </div>
                <div className="grid gap-3 md:grid-cols-2 pt-1">
                  <div className="space-y-1.5 md:col-span-2">
                    <Label htmlFor="edit-room-chat-provider">Chat Provider Filter</Label>
                    <select
                      id="edit-room-chat-provider"
                      className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                      value={editChatProviderFilter}
                      onChange={(e) => {
                        const prefix = e.target.value;
                        setEditChatProviderFilter(prefix);
                        const modelId = chatModelForProvider(models, prefix, editChatModel);
                        if (modelId !== editChatModel) changeEditChatModel(modelId);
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
                    <Label htmlFor="edit-room-chat-model">Chat Model Override</Label>
                    <ModelSelect
                      key={editChatProviderFilter}
                      id="edit-room-chat-model"
                      value={editChatModel}
                      options={filterModelsByProvider(models, editChatProviderFilter).map((m) => ({
                        id: m.id,
                        label: m.owned_by ? `${m.id} (${m.owned_by})` : m.id,
                      }))}
                      emptyLabel="Inherit Character / Global"
                      customPlaceholder={`${editChatProviderFilter || "provider"}/chat-model`}
                      onChange={changeEditChatModel}
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="edit-room-chat-effort">Chat Reasoning Effort</Label>
                    <ReasoningSelect
                      id="edit-room-chat-effort"
                      modelId={effectiveRoomChatModel}
                      models={models}
                      value={editChatReasoning}
                      emptyLabel="Inherit Character / Global"
                      onChange={setEditChatReasoning}
                    />
                  </div>
                  {(isACPModel(effectiveRoomChatModel, models, providers) || editACPMode) && (
                    <div className="space-y-1.5 md:col-span-2">
                      <Label htmlFor="edit-room-acp-mode">ACP Mode Override</Label>
                      <select
                        id="edit-room-acp-mode"
                        className="flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                        value={editACPMode}
                        onChange={(e) => setEditACPMode(e.target.value)}
                      >
                        <option value="">{inheritedACPModeLabel}</option>
                        {acpModeOptions(effectiveRoomChatModel, editACPMode, models).map((mode) => (
                          <option key={mode} value={mode}>
                            {mode}
                          </option>
                        ))}
                      </select>
                      {!chatACP?.available_modes?.length && (
                        <Input
                          aria-label="Custom ACP mode override"
                          placeholder="Custom ACP mode"
                          value={editACPMode}
                          onChange={(e) => setEditACPMode(e.target.value)}
                        />
                      )}
                    </div>
                  )}
                  <div className="space-y-1.5">
                    <Label htmlFor="edit-room-mem-model">Memory Model Override</Label>
                    <ModelSelect
                      id="edit-room-mem-model"
                      value={editMemoryModel}
                      options={llmOptions}
                      emptyLabel="Inherit Character / Global"
                      customPlaceholder="provider/memory-model"
                      onChange={(v) => {
                        setEditMemoryModel(v);
                        const nextEffMem =
                          v ||
                          editRoomTarget?.directMemoryModel ||
                          defaultRoles.memory_model ||
                          effectiveRoomChatModel;
                        setEditMemoryReasoning((cur) =>
                          reconcileReasoningEffort(nextEffMem, cur, models),
                        );
                      }}
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="edit-room-mem-effort">Memory Reasoning Effort</Label>
                    <ReasoningSelect
                      id="edit-room-mem-effort"
                      modelId={effectiveRoomMemoryModel}
                      models={models}
                      value={editMemoryReasoning}
                      emptyLabel="Inherit Character / Global"
                      onChange={setEditMemoryReasoning}
                    />
                  </div>
                  <div className="space-y-1.5 md:col-span-2">
                    <Label htmlFor="edit-room-dec-model">Decision Model Override</Label>
                    <ModelSelect
                      id="edit-room-dec-model"
                      value={editDecisionModel}
                      options={decisionModels.map((m) => ({
                        id: m.id,
                        label: m.label ? `${m.label} (${m.id})` : m.id,
                      }))}
                      emptyLabel="Inherit Character / Global"
                      customPlaceholder="provider/decision-model"
                      onChange={setEditDecisionModel}
                    />
                  </div>
                </div>
                {editRoomTarget?.mode === "group" && (
                  <>
                    <div className="space-y-1.5">
                      <Label>Active Characters ({editCharacterIds.length} selected)</Label>
                      <div className="max-h-36 overflow-y-auto rounded-md border border-input bg-background p-2 space-y-1.5">
                        {characters.map((c) => {
                          const checked = editCharacterIds.includes(c.id);
                          return (
                            <label
                              key={c.id}
                              className="flex items-center gap-2 text-sm cursor-pointer select-none"
                            >
                              <input
                                type="checkbox"
                                checked={checked}
                                onChange={() => toggleEditCharacter(c.id)}
                              />
                              <span>{formatCharacterName(c)}</span>
                            </label>
                          );
                        })}
                      </div>
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor="edit-room-max-turns">Max Character Turns per Input</Label>
                      <Input
                        id="edit-room-max-turns"
                        type="number"
                        min={1}
                        max={20}
                        value={editMaxTurns}
                        onChange={(e) => setEditMaxTurns(Number(e.target.value) || 3)}
                      />
                    </div>
                  </>
                )}
                {errorMsg && (
                  <div className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
                    {errorMsg}
                  </div>
                )}
                <div className="flex justify-end gap-2 pt-2">
                  <Button variant="outline" onClick={() => setEditOpen(false)}>
                    Cancel
                  </Button>
                  <Button
                    disabled={
                      !editTitle.trim() ||
                      (editRoomTarget?.mode === "group" && editCharacterIds.length === 0)
                    }
                    onClick={() => void handleSaveRoomSettings()}
                  >
                    Save Changes
                  </Button>
                </div>
              </div>
            );
          })()}
        </DialogContent>
      </Dialog>

      <DirectoryPickerDialog
        open={dirPickerTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDirPickerTarget(null);
        }}
        client={client}
        initialPath={dirPickerTarget === "edit" ? editWorkDir : newWorkDir}
        onSelect={(selectedPath) => {
          if (dirPickerTarget === "edit") {
            setEditWorkDir(selectedPath);
          } else if (dirPickerTarget === "create") {
            setNewWorkDir(selectedPath);
          }
          setDirPickerTarget(null);
        }}
      />

      <LoomArtifactDrawer
        client={client}
        artifactId={openArtifactId}
        onClose={() => setOpenArtifactId(null)}
      />

      {/* Mobile Actor State & Memory Dialog */}
      {mobile && detail && primaryMember && (
        <Dialog open={mobileInspectorOpen} onOpenChange={setMobileInspectorOpen}>
          <DialogContent>
            <DialogHeader>
              <DialogTitle className="flex items-center gap-2">
                <Brain className="h-4 w-4 text-primary" />
                Actor State &amp; Memory
              </DialogTitle>
              <DialogDescription>
                Inspect affect, values, goals, room memories, and token usage.
              </DialogDescription>
            </DialogHeader>
            {renderErrorBanner("mx-0")}
            {renderCompactionNotice("mx-0")}
            <RoomInspectorBody
              detail={detail}
              primaryMember={primaryMember}
              memories={memories}
              onSelectMember={setInspectedMemberId}
              mediaUrl={getMediaUrl}
              roomUsage={roomUsage}
              onCompact={() => void handleCompactRoom()}
              compacting={compacting}
              activeTurn={activeTurn}
            />
          </DialogContent>
        </Dialog>
      )}

      {/* Delete Room Confirmation Dialog */}
      <Dialog
        open={deleteConfirmRoom !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteConfirmRoom(null);
        }}
      >
        <DialogContent className="max-w-sm">
          <DialogHeader>
            <DialogTitle>Delete Room</DialogTitle>
            <DialogDescription>
              Delete “{deleteConfirmRoom?.room.title}”? This removes the conversation timeline and
              cannot be undone.
            </DialogDescription>
          </DialogHeader>
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="outline" onClick={() => setDeleteConfirmRoom(null)}>
              Cancel
            </Button>
            <Button
              variant="destructive"
              onClick={() => deleteConfirmRoom && void handleDeleteRoom(deleteConfirmRoom.room.id)}
            >
              Delete
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </>
  );

  if (mobile) {
    const showListScreen = mobileView === "list" || !selectedRoomId;
    return (
      <div className="flex h-full min-h-0 flex-1 flex-col overflow-hidden bg-background">
        {showListScreen ? (
          <>
            <header className="flex shrink-0 items-center justify-between gap-2 border-b border-border bg-card px-4 pt-[calc(0.75rem+env(safe-area-inset-top))] pb-3">
              <div className="flex min-w-0 items-center gap-2.5">
                <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-primary text-sm font-bold text-primary-foreground shadow-xs">
                  Q
                </div>
                <span className="truncate text-base font-semibold tracking-tight">Rooms</span>
                <span
                  title={
                    healthy === null ? "Checking…" : healthy ? "System Ready" : "System Degraded"
                  }
                  className={cn(
                    "h-2 w-2 shrink-0 rounded-full",
                    healthy === null
                      ? "bg-muted-foreground"
                      : healthy
                        ? "bg-emerald-500"
                        : "bg-amber-500",
                  )}
                />
              </div>
              <div className="flex shrink-0 items-center gap-2">
                <ThemeSwitcher className="h-8 w-8" />
                <Button size="sm" onClick={() => void openCreateDialog()}>
                  <MessageSquarePlus className="h-4 w-4" />
                  New
                </Button>
              </div>
            </header>

            {renderErrorBanner("mx-3 mt-3")}

            <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-3">
              {rooms.length === 0 ? (
                <div className="flex h-full min-h-[280px] flex-col items-center justify-center gap-3 px-4 text-center">
                  <Bot className="h-10 w-10 text-muted-foreground/60" />
                  <div className="text-base font-medium">No rooms yet</div>
                  <p className="max-w-xs text-xs text-muted-foreground">
                    Create a room to chat with your configured characters on mobile.
                  </p>
                  <Button size="sm" onClick={() => void openCreateDialog()}>
                    <MessageSquarePlus className="h-4 w-4" />
                    Create Room
                  </Button>
                </div>
              ) : (
                <div className="space-y-2 pb-4">
                  {rooms.map((item) => {
                    const active = item.members.filter((m) => m.active);
                    const primary = (active[0] ?? item.members[0])?.character_snapshot;
                    const charName =
                      active.length > 0
                        ? active.map((m) => formatCharacterName(m.character_snapshot)).join(", ")
                        : formatCharacterName(primary ?? { name: "No character" });
                    return (
                      <div
                        key={item.room.id}
                        role="button"
                        tabIndex={0}
                        onClick={() => {
                          setSelectedRoomId(item.room.id);
                          setMobileView("chat");
                        }}
                        onKeyDown={(e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            setSelectedRoomId(item.room.id);
                            setMobileView("chat");
                          }
                        }}
                        className="flex items-center justify-between gap-2 rounded-xl border border-border bg-card px-3.5 py-3 text-left transition-colors active:bg-accent/70 cursor-pointer"
                      >
                        <CharacterAvatar
                          name={primary?.name ?? "Character"}
                          avatarArtifactId={primary?.avatar_artifact_id}
                          mediaUrl={getMediaUrl}
                          size="sm"
                        />
                        <div className="min-w-0 flex-1 space-y-1">
                          <div className="flex items-center gap-2">
                            <span className="truncate text-sm font-semibold">{item.room.title}</span>
                            <Badge variant="outline" className="shrink-0 text-[10px]">
                              {item.room.mode}
                            </Badge>
                          </div>
                          <div className="truncate text-xs text-muted-foreground">
                            {charName} · {item.room.persona_snapshot.name}
                          </div>
                          {item.room.work_dir && (
                            <div
                              className="truncate font-mono text-[11px] text-muted-foreground/80"
                              title={item.room.work_dir}
                            >
                              {item.room.work_dir}
                            </div>
                          )}
                        </div>
                        <div className="flex shrink-0 items-center gap-1">
                          <button
                            type="button"
                            title="Delete room"
                            aria-label={`Delete ${item.room.title}`}
                            className="rounded-md p-2 text-muted-foreground hover:bg-destructive/10 hover:text-destructive cursor-pointer"
                            onClick={(e) => {
                              e.stopPropagation();
                              setDeleteConfirmRoom(item);
                            }}
                          >
                            <Trash2 className="h-4 w-4" />
                          </button>
                          <ChevronRight className="h-4 w-4 text-muted-foreground/70" />
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          </>
        ) : (
          <>
            <header className="flex shrink-0 items-center justify-between gap-2 border-b border-border bg-card/60 px-2.5 pt-[calc(0.625rem+env(safe-area-inset-top))] pb-2.5">
              <div className="flex min-w-0 flex-1 items-center gap-1.5">
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="h-9 w-9 shrink-0"
                  aria-label="Back to rooms"
                  onClick={() => setMobileView("list")}
                >
                  <ArrowLeft className="h-5 w-5" />
                </Button>
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-1.5">
                    <h2 className="truncate text-sm font-semibold">
                      {detail?.room.title ?? "Loading…"}
                    </h2>
                    {(activeTurn || actorPhase) && (
                      <Badge variant="default" className="shrink-0 animate-pulse text-[10px]">
                        {actorPhase || "thinking"}
                      </Badge>
                    )}
                  </div>
                  {detail && (
                    <div className="truncate text-[11px] text-muted-foreground">
                      {activeMembers.length > 0
                        ? activeMembers.map((m) => formatCharacterName(m.character_snapshot)).join(", ")
                        : formatCharacterName(primaryMember?.character_snapshot ?? { name: "—" })}
                      {detail.room.work_dir ? ` · ${detail.room.work_dir}` : ""}
                    </div>
                  )}
                </div>
              </div>
              <div className="flex shrink-0 items-center gap-1.5">
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  className="h-9 w-9"
                  disabled={!detail || !primaryMember}
                  onClick={() => setMobileInspectorOpen(true)}
                  title="Actor State & Memory"
                  aria-label="Actor State & Memory"
                >
                  <Brain className="h-4 w-4" />
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  className="h-9 w-9"
                  disabled={!detail || activeTurn}
                  onClick={() => void openEditDialog()}
                  title={
                    activeTurn
                      ? "Finish or stop the active turn before editing room settings"
                      : "Room settings"
                  }
                  aria-label="Room settings"
                >
                  <SlidersHorizontal className="h-4 w-4" />
                </Button>
              </div>
            </header>

            {renderErrorBanner("mx-3 mt-2.5")}
            {!mobileInspectorOpen && renderCompactionNotice("mx-3 mt-2.5")}

            {!detail ? (
              <div className="flex flex-1 items-center justify-center p-6 text-xs text-muted-foreground">
                Loading room…
              </div>
            ) : (
              <>
                <div
                  ref={mobileTimelineRef}
                  className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-3 py-3"
                >
                  {renderTimelineContent()}
                </div>
                {renderComposer()}
              </>
            )}
          </>
        )}

        {renderDialogs()}
      </div>
    );
  }

  return (
    <div className="relative flex h-full min-h-0 min-w-0 flex-1 overflow-hidden">
      {/* Room Sidebar */}
      <aside className="flex w-68 shrink-0 flex-col border-r border-border bg-card/50">
        <div className="flex items-center justify-between px-4 py-3 border-b border-border">
          <span className="text-sm font-semibold tracking-tight">Rooms</span>
          <Button size="sm" onClick={() => void openCreateDialog()}>
            <MessageSquarePlus className="h-4 w-4" />
            New
          </Button>
        </div>
        <ScrollArea className="flex-1 p-2">
          {rooms.length === 0 ? (
            <div className="px-3 py-8 text-center text-xs text-muted-foreground">
              No rooms yet. Create a character &amp; persona first, then start a room.
            </div>
          ) : (
            <div className="space-y-1">
              {rooms.map((item) => {
                const selected = item.room.id === selectedRoomId;
                const active = item.members.filter((m) => m.active);
                const primary = (active[0] ?? item.members[0])?.character_snapshot;
                const charName =
                  active.length > 0
                    ? active.map((m) => formatCharacterName(m.character_snapshot)).join(", ")
                    : formatCharacterName(primary ?? { name: "No character" });
                return (
                  <div
                    key={item.room.id}
                    className={cn(
                      "group flex items-center justify-between gap-2 rounded-lg px-3 py-2.5 text-sm transition-colors cursor-pointer",
                      selected
                        ? "bg-primary/12 text-foreground font-medium"
                        : "hover:bg-accent/70 text-muted-foreground hover:text-foreground",
                    )}
                    onClick={() => setSelectedRoomId(item.room.id)}
                  >
                    <CharacterAvatar
                      name={primary?.name ?? "Character"}
                      avatarArtifactId={primary?.avatar_artifact_id}
                      mediaUrl={getMediaUrl}
                      size="sm"
                    />
                    <div className="min-w-0 flex-1">
                      <div className="truncate">{item.room.title}</div>
                      <div className="truncate text-xs text-muted-foreground">
                        {charName} · {item.room.persona_snapshot.name}
                      </div>
                    </div>
                    <button
                      type="button"
                      title="Delete room"
                      className="opacity-0 group-hover:opacity-100 rounded p-1 text-muted-foreground hover:text-destructive cursor-pointer"
                      onClick={(e) => {
                        e.stopPropagation();
                        void handleDeleteRoom(item.room.id);
                      }}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                );
              })}
            </div>
          )}
        </ScrollArea>
      </aside>

      {/* Main Conversation */}
      <main className="flex min-w-0 flex-1 flex-col bg-background">
        {!detail ? (
          <div className="flex flex-1 flex-col items-center justify-center gap-3 p-8 text-center">
            <Bot className="h-10 w-10 text-muted-foreground/60" />
            <div className="text-base font-medium">Select or create a chat room</div>
            <p className="max-w-md text-sm text-muted-foreground">
              Characters converse through chat bubbles, invoke tools behind an approval gate,
              remember observed experiences, and evolve their affect and values across turns.
            </p>
            <Button onClick={() => void openCreateDialog()}>Create Room</Button>
          </div>
        ) : (
          <>
            <header className="flex flex-wrap items-center justify-between gap-2 border-b border-border bg-card/40 px-5 py-3">
              <div className="min-w-0">
                <div className="flex items-center gap-2.5 flex-wrap">
                  <h2 className="truncate text-base font-semibold">{detail.room.title}</h2>
                  <Badge variant="secondary">
                    {activeMembers.length > 0
                      ? activeMembers.map((m) => formatCharacterName(m.character_snapshot)).join(", ")
                      : formatCharacterName(primaryMember?.character_snapshot ?? { name: "—" })}
                  </Badge>
                  {detail.room.work_dir && (
                    <Badge
                      variant="outline"
                      className="font-mono text-[11px] max-w-xs truncate"
                      title={detail.room.work_dir}
                    >
                      {detail.room.work_dir}
                    </Badge>
                  )}
                  {(activeTurn || actorPhase) && (
                    <Badge variant="default" className="animate-pulse">
                      {actorPhase || "thinking"}
                    </Badge>
                  )}
                </div>
                <p className="text-xs text-muted-foreground">
                  Persona: {detail.room.persona_snapshot.name} · Mode: {detail.room.mode}
                </p>
              </div>
              <div className="flex min-w-0 flex-wrap items-center gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  disabled={activeTurn}
                  onClick={() => void openEditDialog()}
                  title={
                    activeTurn
                      ? "Finish or stop the active turn before editing room settings"
                      : "Edit room settings"
                  }
                >
                  <SlidersHorizontal className="h-4 w-4" />
                  Room Settings
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={activeTurn || compacting}
                  onClick={() => void handleCompactRoom()}
                >
                  {compacting ? "Compacting…" : "Compact"}
                </Button>
                <Button
                  ref={panelToggleRef}
                  variant="outline"
                  size="sm"
                  aria-expanded={showInspector}
                  aria-controls={showInspector ? "room-side-panel" : undefined}
                  title={showInspector ? "Hide room panel" : "Show State and File Changes"}
                  onClick={() => setShowInspector((prev) => !prev)}
                >
                  <PanelRight className="h-4 w-4" />
                  {showInspector ? "Hide Panel" : "Show State"}
                </Button>
              </div>
            </header>

            {renderErrorBanner("mx-5 mt-3")}
            {renderCompactionNotice("mx-5 mt-3")}

            <ScrollArea className="flex-1 px-5 py-4 [&_[data-radix-scroll-area-viewport]>div]:block!">
              {renderTimelineContent()}
            </ScrollArea>

            {renderComposer()}
          </>
        )}
      </main>

      {detail?.room.id === selectedRoomId && showInspector && (
        <RoomSidePanel
          client={client}
          roomId={detail.room.id}
          workDir={detail.room.work_dir}
          revision={workspaceRevision}
          onClose={() => {
            setShowInspector(false);
            panelToggleRef.current?.focus();
          }}
        >
          {primaryMember ? (
            <RoomInspectorBody
              detail={detail}
              primaryMember={primaryMember}
              memories={memories}
              onSelectMember={setInspectedMemberId}
              mediaUrl={getMediaUrl}
              roomUsage={roomUsage}
              onCompact={() => void handleCompactRoom()}
              compacting={compacting}
              activeTurn={activeTurn}
            />
          ) : (
            <p className="text-xs text-muted-foreground">No actor state available for this room.</p>
          )}
        </RoomSidePanel>
      )}

      {renderDialogs()}
    </div>
  );
}
