import { useEffect, useRef, useState } from "react";
import { Bot, Brain } from "lucide-react";
import type { QClient } from "@/client/api";
import type {
  Character,
  DecisionModelInfo,
  HealthStatus,
  LLMRolesConfig,
  ModelInfo,
  Persona,
  ProviderSummary,
  RoomDetail,
  RoomSummary,
} from "@/client/types";
import { GLASS_PRIMARY_CLASS } from "@/components/app/glassStyles";
import { GlassButton } from "@/components/liquid-glass";
import {
  GlassDialog,
  GlassDialogContent,
  GlassDialogDescription,
  GlassDialogTitle,
} from "@/components/liquid-glass/glass-dialog";
import { toast } from "@/components/liquid-glass/glass-toast";
import { RoomInspectorBody } from "@/features/rooms/RoomInspectorBody";
import { RoomSidePanel } from "@/features/rooms/RoomSidePanel";
import { LoomArtifactDrawer } from "@/features/tools/ToolCards";
import { useRoomSession } from "@/features/rooms/hooks/useRoomSession";
import { useRoomsList } from "@/features/rooms/hooks/useRoomsList";
import { groupTimelineActivity } from "@/features/rooms/timelineActivity";
import { cn } from "@/lib/utils";
import { ChatComposer } from "./components/ChatComposer";
import { ChatTimeline } from "./components/ChatTimeline";
import { RoomCreateDialog } from "./components/RoomCreateDialog";
import { RoomDeleteDialog } from "./components/RoomDeleteDialog";
import { RoomEditDialog } from "./components/RoomEditDialog";
import { RoomHeader } from "./components/RoomHeader";
import { RoomListPane } from "./components/RoomListPane";

function ActiveRoomPane({
  client,
  roomId,
  refreshTick,
  mobile,
  asr,
  onBackMobile,
  onOpenEdit,
  onOpenArtifact,
}: {
  client: QClient;
  roomId: string;
  refreshTick: number;
  mobile: boolean;
  asr?: HealthStatus["asr"];
  onBackMobile?: () => void;
  onOpenEdit: (detail: RoomDetail) => void;
  onOpenArtifact: (artifactId: string) => void;
}) {
  const {
    state,
    loadOlder,
    sendOrCutIn,
    stopTurn,
    retryTurn,
    compactRoom,
    resolveApproval,
    answerQuestion,
    clearError,
  } = useRoomSession(client, roomId, refreshTick);

  const [showInspector, setShowInspector] = useState(false);
  const [mobileInspectorOpen, setMobileInspectorOpen] = useState(false);
  const [inspectedMemberId, setInspectedMemberId] = useState("");
  const panelToggleRef = useRef<HTMLButtonElement | null>(null);

  const detail = state.detail;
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
    ? groupTimelineActivity(state.messages, detail.members, state.toolInvocations, activeTurnId)
    : { byMessageId: {}, liveInvocations: [] };

  const activeMembers = detail?.members.filter((m) => m.active) ?? [];
  const primaryMember =
    detail?.members.find((m) => m.character_id === inspectedMemberId) ??
    activeMembers[0] ??
    detail?.members[0];

  const getMediaUrl = (id: string) => client.mediaUrl(id);

  if (!detail) {
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-2 p-6 text-xs text-muted-foreground">
        {state.errorMsg ? (
          <div className="rounded-lg border border-destructive/40 bg-destructive/10 px-4 py-2 text-destructive">
            {state.errorMsg}
          </div>
        ) : (
          <span>Loading room…</span>
        )}
      </div>
    );
  }

  return (
    <>
      <main className="flex min-w-0 flex-1 flex-col bg-background/70">
        <RoomHeader
          detail={detail}
          activeMembers={activeMembers}
          primaryMember={primaryMember}
          activeTurn={activeTurn}
          actorPhase={state.actorPhase}
          compacting={state.compacting}
          mobile={mobile}
          showInspector={showInspector}
          panelToggleRef={panelToggleRef}
          onBackMobile={onBackMobile}
          onOpenMobileInspector={() => setMobileInspectorOpen(true)}
          onOpenSettings={() => onOpenEdit(detail)}
          onCompact={() => void compactRoom()}
          onToggleInspector={() => setShowInspector((prev) => !prev)}
        />

        {state.errorMsg && (
          <div
            className={cn(
              mobile ? "mx-3 mt-2.5" : "mx-5 mt-3",
              "flex items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3.5 py-2 text-xs text-destructive",
            )}
          >
            <span className="min-w-0 break-words">{state.errorMsg}</span>
            <button type="button" className="shrink-0 underline cursor-pointer" onClick={clearError}>
              Dismiss
            </button>
          </div>
        )}

        {(!mobile || !mobileInspectorOpen) && state.compactionNotice && (
          <p
            role="status"
            className={cn(mobile ? "mx-3 mt-2.5" : "mx-5 mt-3", "text-xs text-muted-foreground")}
          >
            {state.compactionNotice}
          </p>
        )}

        <ChatTimeline
          detail={detail}
          messages={state.messages}
          nextBeforeSeq={state.nextBeforeSeq}
          toolActivityByMessageId={timelineActivity.byMessageId}
          liveInvocations={timelineActivity.liveInvocations}
          liveThinking={state.liveThinking}
          streaming={state.streaming}
          pendingApprovals={state.pendingApprovals}
          pendingQuestions={state.pendingQuestions}
          latestTurn={latestTurn}
          activeTurn={activeTurn}
          mobile={mobile}
          mediaUrl={getMediaUrl}
          onLoadOlder={() => void loadOlder()}
          onOpenArtifact={onOpenArtifact}
          onResolveApproval={resolveApproval}
          onAnswerQuestion={answerQuestion}
          onRetryTurn={(turnId) => void retryTurn(turnId)}
        />

        <ChatComposer
          client={client}
          activeTurn={activeTurn}
          busySubmit={state.busySubmit}
          mobile={mobile}
          asrEnabled={Boolean(asr?.enabled)}
          defaultVoiceSendMode={asr?.voice_send_mode ?? "draft"}
          vadMode={asr?.vad_mode ?? "rms"}
          silenceMs={asr?.silence_ms ?? 1500}
          onSendOrCutIn={sendOrCutIn}
          onStop={() => void stopTurn()}
        />
      </main>

      {!mobile && showInspector && (
        <RoomSidePanel
          client={client}
          roomId={detail.room.id}
          workDir={detail.room.work_dir}
          revision={state.workspaceRevision}
          onClose={() => {
            setShowInspector(false);
            panelToggleRef.current?.focus();
          }}
        >
          {primaryMember ? (
            <RoomInspectorBody
              detail={detail}
              primaryMember={primaryMember}
              memories={state.memories}
              onSelectMember={setInspectedMemberId}
              mediaUrl={getMediaUrl}
              roomUsage={state.roomUsage}
              onCompact={() => void compactRoom()}
              compacting={state.compacting}
              activeTurn={activeTurn}
            />
          ) : (
            <p className="text-xs text-muted-foreground">No actor state available for this room.</p>
          )}
        </RoomSidePanel>
      )}

      {mobile && primaryMember && (
        <GlassDialog open={mobileInspectorOpen} onOpenChange={setMobileInspectorOpen}>
          <GlassDialogContent className="flex max-h-[88dvh] w-[min(32rem,calc(100%-2rem))] flex-col overflow-hidden">
            <GlassDialogTitle className="flex items-center gap-2">
              <Brain className="h-4 w-4 text-primary" aria-hidden="true" />
              Actor State &amp; Memory
            </GlassDialogTitle>
            <GlassDialogDescription>
              Inspect affect, values, goals, room memories, and token usage.
            </GlassDialogDescription>
            {state.compactionNotice && (
              <p role="status" className="text-xs text-muted-foreground">
                {state.compactionNotice}
              </p>
            )}
            <div className="min-h-0 flex-1 overflow-y-auto pr-1">
              <RoomInspectorBody
                detail={detail}
                primaryMember={primaryMember}
                memories={state.memories}
                onSelectMember={setInspectedMemberId}
                mediaUrl={getMediaUrl}
                roomUsage={state.roomUsage}
                onCompact={() => void compactRoom()}
                compacting={state.compacting}
                activeTurn={activeTurn}
              />
            </div>
          </GlassDialogContent>
        </GlassDialog>
      )}
    </>
  );
}

export function RoomsWorkspace({
  client,
  mobile = false,
  healthy = null,
  asr,
  routeRoomId,
  onSelectRoom,
}: {
  client: QClient;
  mobile?: boolean;
  healthy?: boolean | null;
  asr?: HealthStatus["asr"];
  routeRoomId?: string;
  onSelectRoom: (roomId?: string, opts?: { replace?: boolean }) => void;
}) {
  const { rooms, loaded, error: listError, refreshRooms, clearError } = useRoomsList(client);
  const [dialogError, setDialogError] = useState("");
  const [openArtifactId, setOpenArtifactId] = useState<string | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<RoomSummary | null>(null);
  const [roomRefreshTick, setRoomRefreshTick] = useState(0);

  const [createData, setCreateData] = useState<{
    personas: Persona[];
    characters: Character[];
  } | null>(null);

  const [editData, setEditData] = useState<{
    detail: RoomDetail;
    characters: Character[];
    models: ModelInfo[];
    providers: ProviderSummary[];
    defaultRoles: LLMRolesConfig;
    decisionModels: DecisionModelInfo[];
  } | null>(null);

  const selectedRoomId =
    routeRoomId && rooms.some((r) => r.room.id === routeRoomId)
      ? routeRoomId
      : !mobile
        ? (rooms[0]?.room.id ?? "")
        : "";

  useEffect(() => {
    if (!loaded || mobile) return;
    if (rooms.length > 0 && (!routeRoomId || !rooms.some((r) => r.room.id === routeRoomId))) {
      onSelectRoom(rooms[0].room.id, { replace: true });
    }
  }, [loaded, mobile, rooms, routeRoomId, onSelectRoom]);

  const openCreateDialog = async () => {
    setDialogError("");
    try {
      const [pRes, cRes] = await Promise.all([client.listPersonas(), client.listCharacters()]);
      setCreateData({ personas: pRes.items, characters: cRes.items });
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to load personas/characters";
      setDialogError(msg);
      toast.error(msg);
    }
  };

  const openEditDialog = async (detail: RoomDetail) => {
    setDialogError("");
    try {
      const [cRes, mRes, dRes] = await Promise.all([
        client.listCharacters(),
        client.listModels(),
        client.listDecisionModels(),
      ]);
      setEditData({
        detail,
        characters: cRes.items,
        models: mRes.models,
        providers: mRes.providers ?? [],
        defaultRoles: mRes.default_roles ?? {},
        decisionModels: dRes.models,
      });
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to load room settings";
      setDialogError(msg);
      toast.error(msg);
    }
  };

  const handleConfirmDelete = async (roomId: string) => {
    await client.deleteRoom(roomId);
    setDeleteTarget(null);
    toast.success("Room deleted");
    const remaining = await refreshRooms();
    if (selectedRoomId === roomId) {
      onSelectRoom(mobile ? undefined : remaining[0]?.room.id, { replace: true });
    }
  };

  const getMediaUrl = (id: string) => client.mediaUrl(id);
  const effectiveError = dialogError || listError;

  const dialogs = (
    <>
      <RoomCreateDialog
        open={Boolean(createData)}
        onOpenChange={(open) => {
          if (!open) setCreateData(null);
        }}
        client={client}
        personas={createData?.personas ?? []}
        characters={createData?.characters ?? []}
        onCreated={(created) => {
          setCreateData(null);
          toast.success(`Created "${created.room.title}"`);
          void refreshRooms();
          onSelectRoom(created.room.id);
        }}
      />

      <RoomEditDialog
        open={Boolean(editData)}
        onOpenChange={(open) => {
          if (!open) setEditData(null);
        }}
        client={client}
        detail={editData?.detail ?? null}
        characters={editData?.characters ?? []}
        models={editData?.models ?? []}
        providers={editData?.providers ?? []}
        defaultRoles={editData?.defaultRoles ?? {}}
        decisionModels={editData?.decisionModels ?? []}
        onSaved={(roomId) => {
          setEditData(null);
          toast.success("Room settings saved");
          setRoomRefreshTick((n) => n + 1);
          void refreshRooms();
          onSelectRoom(roomId, { replace: true });
        }}
      />

      <RoomDeleteDialog
        room={deleteTarget}
        onClose={() => setDeleteTarget(null)}
        onConfirmDelete={handleConfirmDelete}
      />

      <LoomArtifactDrawer
        client={client}
        artifactId={openArtifactId}
        onClose={() => setOpenArtifactId(null)}
      />
    </>
  );

  if (mobile) {
    if (!selectedRoomId) {
      return (
        <div className="flex h-full min-h-0 flex-1 flex-col overflow-hidden bg-background/70">
          <RoomListPane
            rooms={rooms}
            selectedRoomId=""
            mobile
            healthy={healthy}
            errorMsg={effectiveError}
            mediaUrl={getMediaUrl}
            onSelectRoom={(id) => onSelectRoom(id)}
            onCreateClick={() => void openCreateDialog()}
            onDeleteRequest={setDeleteTarget}
            onDismissError={() => {
              setDialogError("");
              clearError();
            }}
          />
          {dialogs}
        </div>
      );
    }

    return (
      <div className="flex h-full min-h-0 flex-1 flex-col overflow-hidden bg-background/70">
        <ActiveRoomPane
          key={selectedRoomId}
          client={client}
          roomId={selectedRoomId}
          refreshTick={roomRefreshTick}
          mobile
          asr={asr}
          onBackMobile={() => onSelectRoom(undefined)}
          onOpenEdit={(d) => void openEditDialog(d)}
          onOpenArtifact={setOpenArtifactId}
        />
        {dialogs}
      </div>
    );
  }

  return (
    <div className="relative flex h-full min-h-0 min-w-0 flex-1 overflow-hidden">
      <RoomListPane
        rooms={rooms}
        selectedRoomId={selectedRoomId}
        errorMsg={effectiveError}
        mediaUrl={getMediaUrl}
        onSelectRoom={(id) => onSelectRoom(id)}
        onCreateClick={() => void openCreateDialog()}
        onDeleteRequest={setDeleteTarget}
        onDismissError={() => {
          setDialogError("");
          clearError();
        }}
      />

      {!selectedRoomId ? (
        <main className="flex min-w-0 flex-1 flex-col items-center justify-center gap-3 bg-background/70 p-8 text-center">
          <Bot className="h-10 w-10 text-muted-foreground/60" aria-hidden="true" />
          <div className="text-base font-medium">Select or create a chat room</div>
          <p className="max-w-md text-sm text-muted-foreground">
            Characters converse through chat bubbles, invoke tools behind an approval gate,
            remember observed experiences, and evolve their affect and values across turns.
          </p>
          <GlassButton
            type="button"
            material="tinted"
            onClick={() => void openCreateDialog()}
            className={GLASS_PRIMARY_CLASS}
          >
            Create Room
          </GlassButton>
        </main>
      ) : (
        <ActiveRoomPane
          key={selectedRoomId}
          client={client}
          roomId={selectedRoomId}
          refreshTick={roomRefreshTick}
          mobile={false}
          asr={asr}
          onOpenEdit={(d) => void openEditDialog(d)}
          onOpenArtifact={setOpenArtifactId}
        />
      )}

      {dialogs}
    </div>
  );
}
