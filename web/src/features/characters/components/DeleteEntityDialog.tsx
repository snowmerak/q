import { useState } from "react";
import { Trash2 } from "lucide-react";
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

export function DeleteEntityDialog({
  open,
  title,
  description,
  slideLabel,
  errorFallback = "Failed to delete",
  onClose,
  onConfirm,
}: {
  open: boolean;
  title: string;
  description: string;
  slideLabel: string;
  errorFallback?: string;
  onClose: () => void;
  onConfirm: () => Promise<void>;
}) {
  const [errorMsg, setErrorMsg] = useState("");

  return (
    <GlassDialog
      alert
      open={open}
      onOpenChange={(nextOpen) => {
        if (!nextOpen) {
          setErrorMsg("");
          onClose();
        }
      }}
    >
      <GlassDialogContent>
        {open && (
          <>
            <GlassDialogIcon className="bg-destructive/12 text-destructive">
              <Trash2 className="h-5 w-5" aria-hidden="true" />
            </GlassDialogIcon>
            <GlassDialogTitle>{title}</GlassDialogTitle>
            <GlassDialogDescription>{description}</GlassDialogDescription>

            <GlassSlideToConfirm
              key={`${title}:${slideLabel}`}
              size="md"
              fillClassName="bg-destructive text-destructive-foreground"
              pendingLabel="Deleting…"
              successLabel="Deleted"
              errorLabel="Failed — slide again"
              onConfirm={async () => {
                setErrorMsg("");
                await onConfirm();
              }}
              onConfirmError={(err) => {
                setErrorMsg(err instanceof Error ? err.message : errorFallback);
              }}
              className="w-full"
            >
              {slideLabel}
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
