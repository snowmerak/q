import { useEffect, useMemo, useState } from "react";
import {
  ArrowUp,
  ChevronRight,
  Eye,
  EyeOff,
  Folder,
  FolderOpen,
  HardDrive,
  Loader2,
  RefreshCw,
  Search,
} from "lucide-react";
import { QAPIError, type QClient } from "@/client/api";
import type { FSDirectoryListResponse } from "@/client/types";
import { GlassButton } from "@/components/liquid-glass";
import { GLASS_PRIMARY_CLASS } from "@/components/app/glassStyles";
import {
  GlassDialog,
  GlassDialogContent,
  GlassDialogDescription,
  GlassDialogFooter,
  GlassDialogTitle,
} from "@/components/liquid-glass/glass-dialog";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import { cn } from "@/lib/utils";

interface DirectoryRequest {
  seq: number;
  targetPath?: string;
  showHidden: boolean;
  allowFallbackToDefault: boolean;
}

function DirectoryPickerSession({
  client,
  initialPath,
  title,
  description,
  onClose,
  onSelect,
}: {
  client: QClient;
  initialPath?: string;
  title: string;
  description: string;
  onClose: () => void;
  onSelect: (path: string) => void;
}) {
  const [data, setData] = useState<FSDirectoryListResponse | null>(null);
  const [showHidden, setShowHidden] = useState(false);
  const [filterText, setFilterText] = useState("");
  const [loading, setLoading] = useState(true);
  const [errorMsg, setErrorMsg] = useState("");
  const [infoMsg, setInfoMsg] = useState("");
  const [request, setRequest] = useState<DirectoryRequest>(() => ({
    seq: 1,
    targetPath: initialPath?.trim() || undefined,
    showHidden: false,
    allowFallbackToDefault: Boolean(initialPath?.trim()),
  }));

  useEffect(() => {
    let active = true;
    const cleanTarget = request.targetPath?.trim() || undefined;

    const run = async () => {
      try {
        const res = await client.listDirectories({
          path: cleanTarget,
          show_hidden: request.showHidden,
        });
        if (!active) return;
        setData(res);
      } catch (err) {
        if (!active) return;
        if (
          cleanTarget &&
          request.allowFallbackToDefault &&
          err instanceof QAPIError &&
          (err.status === 400 || err.status === 403 || err.status === 404)
        ) {
          try {
            const fallback = await client.listDirectories({ show_hidden: request.showHidden });
            if (!active) return;
            setData(fallback);
            setInfoMsg("Previous path unavailable; showing default directory.");
            return;
          } catch (fallbackErr) {
            if (!active) return;
            setErrorMsg(
              fallbackErr instanceof Error ? fallbackErr.message : "Failed to load directories",
            );
            return;
          }
        }
        setErrorMsg(err instanceof Error ? err.message : "Failed to load directories");
      } finally {
        if (active) setLoading(false);
      }
    };

    void run();
    return () => {
      active = false;
    };
  }, [client, request]);

  const queueDirectoryLoad = (
    targetPath?: string,
    opts?: { showHidden?: boolean; allowFallbackToDefault?: boolean; clearFilter?: boolean },
  ) => {
    const nextHidden = opts?.showHidden ?? showHidden;
    setLoading(true);
    setErrorMsg("");
    if (!opts?.allowFallbackToDefault) {
      setInfoMsg("");
    }
    if (opts?.clearFilter) {
      setFilterText("");
    }
    setRequest((prev) => ({
      seq: prev.seq + 1,
      targetPath: targetPath?.trim() || undefined,
      showHidden: nextHidden,
      allowFallbackToDefault: Boolean(opts?.allowFallbackToDefault),
    }));
  };

  const handleToggleHidden = () => {
    const nextHidden = !showHidden;
    setShowHidden(nextHidden);
    queueDirectoryLoad(data?.current_path || initialPath, {
      showHidden: nextHidden,
      clearFilter: false,
    });
  };

  const filteredEntries = useMemo(() => {
    const entries = data?.entries ?? [];
    const q = filterText.trim().toLowerCase();
    if (!q) return entries;
    return entries.filter((e) => e.name.toLowerCase().includes(q));
  }, [data?.entries, filterText]);

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-hidden">
      <div className="flex flex-wrap items-center gap-2 pr-6">
        <GlassDialogTitle>{title}</GlassDialogTitle>
        {data?.restricted_to_allowed_roots && (
          <span className="inline-flex items-center rounded-full border border-border bg-muted/70 px-2 py-0.5 text-[10px] font-medium text-muted-foreground">
            allowed_roots
          </span>
        )}
      </div>
      <GlassDialogDescription>{description}</GlassDialogDescription>

      {data && data.roots.length > 0 && (
        <div className="flex items-center gap-1.5 overflow-x-auto pb-0.5">
          {data.roots.map((root) => {
            const active = data.current_path === root.path;
            return (
              <GlassButton
                key={root.path}
                type="button"
                size="sm"
                material={active ? "tinted" : "clear"}
                icon={<HardDrive className="h-3 w-3" aria-hidden="true" />}
                iconPosition="start"
                title={root.path}
                disabled={loading}
                onClick={() => queueDirectoryLoad(root.path, { clearFilter: true })}
                className={cn("h-7 shrink-0 px-2.5 text-xs", active && GLASS_PRIMARY_CLASS)}
              >
                {root.label}
              </GlassButton>
            );
          })}
        </div>
      )}

      <div className="flex items-center gap-2">
        <GlassButton
          type="button"
          size="sm"
          icon={<ArrowUp aria-hidden="true" />}
          iconPosition="start"
          disabled={!data?.parent_path || loading}
          onClick={() =>
            data?.parent_path && queueDirectoryLoad(data.parent_path, { clearFilter: true })
          }
          title="Go to parent directory"
          aria-label="Go to parent directory"
          className="h-8 shrink-0 px-2.5"
        >
          <span className="hidden sm:inline">Up</span>
        </GlassButton>

        <div className="flex min-w-0 flex-1 items-center gap-0.5 overflow-x-auto rounded-lg border border-border bg-muted/40 px-2 py-1 text-xs">
          {(data?.breadcrumbs ?? []).map((crumb, idx) => {
            const isLast = idx === (data?.breadcrumbs.length ?? 0) - 1;
            return (
              <div key={crumb.path} className="flex shrink-0 items-center gap-0.5">
                {idx > 0 && <ChevronRight className="h-3 w-3 text-muted-foreground" />}
                <button
                  type="button"
                  disabled={loading}
                  onClick={() => queueDirectoryLoad(crumb.path, { clearFilter: true })}
                  className={cn(
                    "cursor-pointer rounded px-1.5 py-0.5 font-mono transition-colors",
                    isLast
                      ? "bg-background font-semibold text-foreground"
                      : "text-muted-foreground hover:bg-accent hover:text-foreground",
                  )}
                  title={crumb.path}
                >
                  {crumb.label}
                </button>
              </div>
            );
          })}
          {!data && <span className="px-1 text-muted-foreground">Loading…</span>}
        </div>

        <GlassButton
          type="button"
          size="sm"
          material={showHidden ? "tinted" : "clear"}
          icon={
            showHidden ? (
              <Eye aria-hidden="true" />
            ) : (
              <EyeOff aria-hidden="true" />
            )
          }
          iconPosition="start"
          disabled={loading}
          onClick={handleToggleHidden}
          title={showHidden ? "Hide dotfiles" : "Show hidden folders"}
          aria-label={showHidden ? "Hide dotfiles" : "Show hidden folders"}
          className={cn(
            "h-8 shrink-0 px-2.5 text-xs",
            showHidden && GLASS_PRIMARY_CLASS,
          )}
        >
          <span className="hidden sm:inline">Hidden</span>
        </GlassButton>
      </div>

      <GlassInput
        size="sm"
        start={<Search className="h-3.5 w-3.5" aria-hidden="true" />}
        value={filterText}
        onValueChange={setFilterText}
        placeholder="Filter folders in current directory…"
        aria-label="Filter folders"
        className="w-full"
      />

      {infoMsg && (
        <div className="rounded-md border border-border bg-muted/50 px-3 py-1.5 text-xs text-muted-foreground">
          {infoMsg}
        </div>
      )}

      {errorMsg && (
        <div className="flex items-center justify-between gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
          <span className="min-w-0 break-words">{errorMsg}</span>
          <GlassButton
            type="button"
            size="sm"
            icon={<RefreshCw className="h-3 w-3" aria-hidden="true" />}
            iconPosition="start"
            className="h-7 shrink-0 px-2 text-xs"
            onClick={() =>
              queueDirectoryLoad(data?.current_path || initialPath, { clearFilter: false })
            }
          >
            Retry
          </GlassButton>
        </div>
      )}

      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain rounded-xl border border-border bg-background/90">
        {loading && !data ? (
          <div className="flex h-44 items-center justify-center gap-2 text-xs text-muted-foreground">
            <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
            Loading folders…
          </div>
        ) : filteredEntries.length === 0 ? (
          <div className="flex h-44 flex-col items-center justify-center gap-1.5 px-4 text-center text-xs text-muted-foreground">
            <FolderOpen className="h-6 w-6 opacity-50" aria-hidden="true" />
            <span>
              {filterText.trim()
                ? "No folders match your filter."
                : "No subdirectories in this folder."}
            </span>
          </div>
        ) : (
          <div className="divide-y divide-border/60">
            {filteredEntries.map((entry) => (
              <button
                key={entry.path}
                type="button"
                disabled={loading}
                onClick={() => queueDirectoryLoad(entry.path, { clearFilter: true })}
                className="flex w-full cursor-pointer items-center justify-between gap-2 px-3 py-2.5 text-left text-sm transition-colors hover:bg-accent/70 active:bg-accent disabled:opacity-60"
              >
                <div className="flex min-w-0 items-center gap-2.5">
                  <Folder className="h-4 w-4 shrink-0 text-primary/80" aria-hidden="true" />
                  <span
                    className={cn(
                      "truncate",
                      entry.hidden ? "text-muted-foreground" : "text-foreground",
                    )}
                  >
                    {entry.name}
                  </span>
                </div>
                <ChevronRight className="h-4 w-4 shrink-0 text-muted-foreground/70" />
              </button>
            ))}
          </div>
        )}
      </div>

      {data?.truncated && (
        <div className="text-[11px] text-muted-foreground">
          Showing the first {data.entries.length} folders in this directory.
        </div>
      )}

      <div className="flex flex-col gap-2 border-t border-border/70 pt-2">
        <div
          className="min-w-0 truncate rounded-md border border-border bg-muted/40 px-2.5 py-1.5 font-mono text-xs text-foreground"
          title={data?.current_path ?? ""}
        >
          {data?.current_path || "—"}
        </div>
        <GlassDialogFooter>
          <GlassButton type="button" onClick={onClose}>
            Cancel
          </GlassButton>
          <GlassButton
            type="button"
            material="tinted"
            disabled={!data?.current_path || loading}
            onClick={() => {
              if (data?.current_path) {
                onSelect(data.current_path);
                onClose();
              }
            }}
            className={GLASS_PRIMARY_CLASS}
          >
            Select Folder
          </GlassButton>
        </GlassDialogFooter>
      </div>
    </div>
  );
}

export function DirectoryPickerDialog({
  open,
  onOpenChange,
  client,
  initialPath,
  title = "Select Working Directory",
  description = "Browse server folders and choose a working directory for this room.",
  onSelect,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  client: QClient;
  initialPath?: string;
  title?: string;
  description?: string;
  onSelect: (path: string) => void;
}) {
  return (
    <GlassDialog open={open} onOpenChange={onOpenChange}>
      <GlassDialogContent className="flex h-[min(85dvh,640px)] max-h-[88dvh] w-[min(42rem,calc(100%-2rem))] flex-col overflow-hidden">
        {open && (
          <DirectoryPickerSession
            key={initialPath ?? ""}
            client={client}
            initialPath={initialPath}
            title={title}
            description={description}
            onClose={() => onOpenChange(false)}
            onSelect={onSelect}
          />
        )}
      </GlassDialogContent>
    </GlassDialog>
  );
}
