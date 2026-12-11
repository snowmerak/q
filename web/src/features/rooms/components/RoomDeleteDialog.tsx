import { useState } from "react";
import { Trash2 } from "lucide-react";
import type { RoomSummary } from "@/client/types";
import { GlassSlideToConfirm } from "@/components/liquid-glass";
import {
  GlassDialog,
  GlassDialogClose,
  GlassDialogContent,
  GlassDialogDescription,
  GlassDialogFooter,
  GlassDialogIcon,
  GlassDialogTitle,
} from "@/components/liquid-glass/glass-dialog";

export function RoomDeleteDialog({
  room,
  onClose,
  onConfirmDelete,
}: {
  room: RoomSummary | null;
  onClose: () => void;
  onConfirmDelete: (roomId: string) => Promise<void>;
}) {
  const [errorMsg, setErrorMsg] = useState("");

  return (
    <GlassDialog
      alert
      open={Boolean(room)}
      onOpenChange={(open) => {
        if (!open) {
          setErrorMsg("");
          onClose();
        }
      }}
    >
      <GlassDialogContent>
        {room && (
          <>
            <GlassDialogIcon className="bg-destructive/12 text-destructive">
              <Trash2 className="h-5 w-5" aria-hidden="true" />
            </GlassDialogIcon>
            <GlassDialogTitle>Delete Room</GlassDialogTitle>
            <GlassDialogDescription>
              Delete “{room.room.title}”? This removes the conversation timeline and cannot be
              undone.
            </GlassDialogDescription>

            <GlassSlideToConfirm
              key={room.room.id}
              size="md"
              fillClassName="bg-destructive text-destructive-foreground"
              pendingLabel="Deleting…"
              successLabel="Deleted"
              errorLabel="Failed — slide again"
              onConfirm={async () => {
                setErrorMsg("");
                await onConfirmDelete(room.room.id);
              }}
              onConfirmError={(err) => {
                setErrorMsg(err instanceof Error ? err.message : "Failed to delete room");
              }}
              className="w-full"
            >
              Slide to delete room
            </GlassSlideToConfirm>

            {errorMsg && (
              <div className="rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
                {errorMsg}
              </div>
            )}

            <GlassDialogFooter>
              <GlassDialogClose
                variant="quiet"
                onClick={() => {
                  setErrorMsg("");
                  onClose();
                }}
              >
                Cancel
              </GlassDialogClose>
            </GlassDialogFooter>
          </>
        )}
      </GlassDialogContent>
    </GlassDialog>
  );
}
