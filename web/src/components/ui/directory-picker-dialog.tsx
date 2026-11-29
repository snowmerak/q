import { useCallback, useEffect, useMemo, useRef, useState } from "react";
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
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";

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
  const [data, setData] = useState<FSDirectoryListResponse | null>(null);
  const [showHidden, setShowHidden] = useState(false);
  const [filterText, setFilterText] = useState("");
  const [loading, setLoading] = useState(false);
  const [errorMsg, setErrorMsg] = useState("");
  const [infoMsg, setInfoMsg] = useState("");

  const reqSeqRef = useRef(0);
  const currentPathRef = useRef("");
  currentPathRef.current = data?.current_path ?? "";

  const loadDirectory = useCallback(
    async (
      targetPath?: string,
      opts?: { showHidden?: boolean; allowFallbackToDefault?: boolean; clearFilter?: boolean },
    ) => {
      const seq = ++reqSeqRef.current;
      const hiddenFlag = opts?.showHidden ?? showHidden;
      const cleanTarget = targetPath?.trim() || undefined;
      setLoading(true);
      setErrorMsg("");
      if (!opts?.allowFallbackToDefault) {
        setInfoMsg("");
      }
      if (opts?.clearFilter) {
        setFilterText("");
      }
      try {
        const res = await client.listDirectories({
          path: cleanTarget,
          show_hidden: hiddenFlag,
        });
        if (seq !== reqSeqRef.current) return;
        setData(res);
      } catch (err) {
        if (seq !== reqSeqRef.current) return;
        if (
          cleanTarget &&
          opts?.allowFallbackToDefault &&
          err instanceof QAPIError &&
          (err.status === 400 || err.status === 403 || err.status === 404)
        ) {
          try {
            const fallback = await client.listDirectories({ show_hidden: hiddenFlag });
            if (seq !== reqSeqRef.current) return;
            setData(fallback);
            setInfoMsg("Previous path unavailable; showing default directory.");
            return;
          } catch (fallbackErr) {
            if (seq !== reqSeqRef.current) return;
            setErrorMsg(
              fallbackErr instanceof Error ? fallbackErr.message : "Failed to load directories",
            );
            return;
          }
        }
        setErrorMsg(err instanceof Error ? err.message : "Failed to load directories");
      } finally {
        if (seq === reqSeqRef.current) {
          setLoading(false);
        }
      }
    },
    [client, showHidden],
  );

  useEffect(() => {
    if (!open) {
      reqSeqRef.current += 1;
      setLoading(false);
      setData(null);
      setFilterText("");
      setErrorMsg("");
      setInfoMsg("");
      return;
    }
    setData(null);
    void loadDirectory(initialPath, {
      showHidden,
      allowFallbackToDefault: Boolean(initialPath?.trim()),
      clearFilter: true,
    });
    // Trigger initial load when the dialog opens or initialPath changes while open.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, initialPath]);

  const handleToggleHidden = () => {
    const next = !showHidden;
    setShowHidden(next);
    void loadDirectory(currentPathRef.current || initialPath, {
      showHidden: next,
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
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        overlayClassName="z-[60]"
        className="z-[60] flex h-[min(85dvh,640px)] max-h-[88dvh] max-w-2xl flex-col gap-3 overflow-hidden"
      >
        <DialogHeader>
          <div className="flex flex-wrap items-center gap-2 pr-6">
            <DialogTitle>{title}</DialogTitle>
            {data?.restricted_to_allowed_roots && (
              <Badge variant="outline" className="text-[10px]">
                allowed_roots
              </Badge>
            )}
          </div>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>

        {/* Quick-access roots */}
        {data && data.roots.length > 0 && (
          <div className="flex items-center gap-1.5 overflow-x-auto pb-0.5">
            {data.roots.map((root) => {
              const active = data.current_path === root.path;
              return (
                <Button
                  key={root.path}
                  type="button"
                  size="sm"
                  variant={active ? "secondary" : "outline"}
                  className="h-7 shrink-0 gap-1.5 px-2.5 text-xs"
                  title={root.path}
                  disabled={loading}
                  onClick={() => void loadDirectory(root.path, { clearFilter: true })}
                >
                  <HardDrive className="h-3 w-3" />
                  <span>{root.label}</span>
                </Button>
              );
            })}
          </div>
        )}

        {/* Toolbar: Up + Breadcrumbs + Hidden Toggle */}
        <div className="flex items-center gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="h-8 shrink-0 px-2.5"
            disabled={!data?.parent_path || loading}
            onClick={() =>
              data?.parent_path && void loadDirectory(data.parent_path, { clearFilter: true })
            }
            title="Go to parent directory"
          >
            <ArrowUp className="h-3.5 w-3.5" />
            <span className="hidden sm:inline">Up</span>
          </Button>

          <div className="flex min-w-0 flex-1 items-center gap-0.5 overflow-x-auto rounded-md border border-border bg-muted/30 px-2 py-1 text-xs">
            {(data?.breadcrumbs ?? []).map((crumb, idx) => {
              const isLast = idx === (data?.breadcrumbs.length ?? 0) - 1;
              return (
                <div key={crumb.path} className="flex shrink-0 items-center gap-0.5">
                  {idx > 0 && <ChevronRight className="h-3 w-3 text-muted-foreground" />}
                  <button
                    type="button"
                    disabled={loading}
                    onClick={() => void loadDirectory(crumb.path, { clearFilter: true })}
                    className={cn(
                      "rounded px-1.5 py-0.5 font-mono transition-colors cursor-pointer",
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

          <Button
            type="button"
            size="sm"
            variant={showHidden ? "secondary" : "outline"}
            className="h-8 shrink-0 px-2.5 text-xs"
            disabled={loading}
            onClick={handleToggleHidden}
            title={showHidden ? "Hide dotfiles" : "Show hidden folders"}
          >
            {showHidden ? <Eye className="h-3.5 w-3.5" /> : <EyeOff className="h-3.5 w-3.5" />}
            <span className="hidden sm:inline">Hidden</span>
          </Button>
        </div>

        {/* Filter input */}
        <div className="relative">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={filterText}
            onChange={(e) => setFilterText(e.target.value)}
            placeholder="Filter folders in current directory…"
            className="h-8 pl-8 text-sm sm:text-xs"
          />
        </div>

        {infoMsg && (
          <div className="rounded-md border border-border bg-muted/50 px-3 py-1.5 text-xs text-muted-foreground">
            {infoMsg}
          </div>
        )}

        {errorMsg && (
          <div className="flex items-center justify-between gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
            <span className="min-w-0 break-words">{errorMsg}</span>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-7 shrink-0 px-2 text-xs"
              onClick={() =>
                void loadDirectory(currentPathRef.current || initialPath, { clearFilter: false })
              }
            >
              <RefreshCw className="h-3 w-3" />
              Retry
            </Button>
          </div>
        )}

        {/* Subdirectory list */}
        <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain rounded-lg border border-border bg-background">
          {loading && !data ? (
            <div className="flex h-44 items-center justify-center gap-2 text-xs text-muted-foreground">
              <Loader2 className="h-4 w-4 animate-spin" />
              Loading folders…
            </div>
          ) : filteredEntries.length === 0 ? (
            <div className="flex h-44 flex-col items-center justify-center gap-1.5 px-4 text-center text-xs text-muted-foreground">
              <FolderOpen className="h-6 w-6 opacity-50" />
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
                  onClick={() => void loadDirectory(entry.path, { clearFilter: true })}
                  className="flex w-full items-center justify-between gap-2 px-3 py-2.5 text-left text-sm transition-colors hover:bg-accent/70 active:bg-accent cursor-pointer disabled:opacity-60"
                >
                  <div className="flex min-w-0 items-center gap-2.5">
                    <Folder className="h-4 w-4 shrink-0 text-primary/80" />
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

        {/* Selected current path & confirmation footer */}
        <div className="flex flex-col gap-2.5 border-t border-border pt-2 sm:flex-row sm:items-center sm:justify-between">
          <div
            className="min-w-0 flex-1 truncate rounded-md border border-border bg-muted/30 px-2.5 py-1.5 font-mono text-xs text-foreground"
            title={data?.current_path ?? ""}
          >
            {data?.current_path || "—"}
          </div>
          <div className="flex justify-end gap-2 shrink-0">
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button
              type="button"
              disabled={!data?.current_path || loading}
              onClick={() => {
                if (data?.current_path) {
                  onSelect(data.current_path);
                  onOpenChange(false);
                }
              }}
            >
              Select Folder
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
