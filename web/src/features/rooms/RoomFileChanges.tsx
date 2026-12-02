import { useEffect, useState } from "react";
import { FileDiff, RefreshCw } from "lucide-react";
import type { QClient } from "@/client/api";
import type { RoomChangedFile, RoomFileChangesResponse, RoomFilePatch } from "@/client/types";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

const emptyMessages = {
  no_work_dir: "Set a working directory in Room Settings to show Git changes.",
  missing_work_dir: "This room’s working directory no longer exists.",
  not_repository: "This working directory is outside a Git worktree.",
  git_unavailable: "Git is required to show file changes.",
};

const fileStatuses: Record<string, string> = {
  A: "Added", M: "Modified", D: "Deleted", T: "Type changed", U: "Unmerged", "?": "Untracked",
};

function FileStatus({ status, label }: { status: string; label?: string }) {
  if (status === " ") return null;
  return (
    <span
      className={cn(
        "rounded border px-1 font-mono text-[10px] leading-4",
        status === "D" && "border-destructive/25 bg-destructive/8 text-destructive",
        (status === "A" || status === "?") && "border-emerald-600/30 bg-emerald-500/10 text-emerald-800 dark:text-emerald-300",
        status === "M" && "border-amber-500/30 bg-amber-500/10 text-amber-800 dark:text-amber-300",
      )}
      title={[label, fileStatuses[status] ?? status].filter(Boolean).join(" · ")}
    >
      {status}
    </span>
  );
}

function ChangedFileRow({ file, active, onSelect }: { file: RoomChangedFile; active: boolean; onSelect: () => void }) {
  const slash = file.path.lastIndexOf("/");
  return (
    <button
      type="button"
      aria-pressed={active}
      title={file.path}
      onClick={onSelect}
      className={cn(
        "flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-left outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring",
        active ? "bg-primary/10 text-foreground" : "hover:bg-accent/70",
      )}
    >
      <FileDiff className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
      <span className="min-w-0 flex-1 font-mono text-xs leading-4">
        <span className="block truncate font-medium">{file.path.slice(slash + 1)}</span>
        {slash !== -1 && <span className="block truncate text-[10px] text-muted-foreground">{file.path.slice(0, slash)}</span>}
      </span>
      {file.index === "?" ? (
        <FileStatus status="?" />
      ) : (
        <>
          <FileStatus status={file.index} label="Staged" />
          <FileStatus status={file.worktree} label="Working tree" />
        </>
      )}
    </button>
  );
}

function DiffBlock({ title, content }: { title: string; content: string }) {
  const lines = content.replace(/\n$/, "").split("\n");
  const maxLines = 3000;
  const firstHunk = lines.findIndex((line) => line.startsWith("@@"));
  return (
    <section className="overflow-hidden rounded-lg border bg-background">
      <h3 className="border-b bg-muted/55 px-2.5 py-1.5 text-xs font-medium">{title}</h3>
      <div className="overflow-x-auto">
        <pre className="w-max min-w-full py-1 font-mono text-[11px] leading-5 [tab-size:4]">
          {lines.slice(0, maxLines).map((line, index) => {
            const inHunk = firstHunk >= 0 && index >= firstHunk;
            return (
              <span
                key={index}
                className={cn(
                  "block px-2.5",
                  !inHunk && "text-muted-foreground",
                  line.startsWith("@@") && "bg-primary/8 text-primary",
                  inHunk && line.startsWith("+") && "bg-emerald-500/12 text-emerald-900 dark:text-emerald-200",
                  inHunk && line.startsWith("-") && "bg-destructive/12 text-red-900 dark:text-red-200",
                )}
              >
                {line || " "}
              </span>
            );
          })}
        </pre>
      </div>
      {lines.length > maxLines && (
        <p className="border-t px-2.5 py-1.5 text-xs text-muted-foreground">Showing the first {maxLines} lines.</p>
      )}
    </section>
  );
}

export function RoomFileChanges({ client, roomId, workDir, revision }: {
  client: QClient;
  roomId: string;
  workDir?: string;
  revision: number;
}) {
  const [refresh, setRefresh] = useState(0);
  const [changes, setChanges] = useState<RoomFileChangesResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [listError, setListError] = useState("");
  const [selected, setSelected] = useState("");
  const [diff, setDiff] = useState<{ path: string; patch?: RoomFilePatch; error?: string } | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setListError("");
    const timer = window.setTimeout(() => {
      void client.listRoomFileChanges(roomId, controller.signal)
        .then((result) => {
          if (controller.signal.aborted) return;
          setChanges(result);
          setSelected((path) => result.files.some((file) => file.path === path) ? path : (result.files[0]?.path ?? ""));
        })
        .catch((error: unknown) => {
          if (!controller.signal.aborted) {
            setListError(error instanceof Error ? error.message : "Could not load Git changes.");
          }
        })
        .finally(() => {
          if (!controller.signal.aborted) setLoading(false);
        });
    }, 120);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [client, roomId, revision, refresh]);

  useEffect(() => {
    if (!selected || !changes?.files.some((file) => file.path === selected)) return;
    const controller = new AbortController();
    setDiff(null);
    void client.getRoomFilePatch(roomId, selected, controller.signal).then((patch) => {
      if (!controller.signal.aborted) setDiff({ path: selected, patch });
    }).catch((error: unknown) => {
      if (!controller.signal.aborted) {
        setDiff({ path: selected, error: error instanceof Error ? error.message : "Could not load the diff." });
      }
    });
    return () => controller.abort();
  }, [client, roomId, changes, selected]);

  const selectedFile = changes?.files.find((file) => file.path === selected);
  const selectedDiff = diff?.path === selected ? diff : null;

  return (
    <div className="flex h-full min-h-0 min-w-0 flex-col">
      <div className="flex shrink-0 items-center justify-between gap-2 border-b px-3 py-2">
        <div className="min-w-0">
          <div className="text-xs font-medium">
            {changes?.state === "ready" ? `${changes.files.length}${changes.truncated ? "+" : ""} changed ${changes.files.length === 1 ? "file" : "files"}` : "Git working tree"}
          </div>
          {workDir && <div className="truncate font-mono text-[10px] text-muted-foreground" title={workDir}>{workDir}</div>}
        </div>
        <Button
          type="button"
          size="icon"
          variant="ghost"
          className="h-7 w-7 shrink-0"
          aria-label="Refresh file changes"
          title="Refresh file changes"
          disabled={loading}
          onClick={() => setRefresh((value) => value + 1)}
        >
          <RefreshCw className={cn("h-4 w-4", loading && "animate-spin")} />
        </Button>
      </div>

      {listError && <p role="alert" className="shrink-0 px-3 py-2 text-xs text-destructive">{listError}</p>}
      {!changes && loading && <p role="status" className="p-3 text-xs text-muted-foreground">Reading Git changes…</p>}
      {changes && changes.state !== "ready" && <p className="p-3 text-xs text-muted-foreground">{emptyMessages[changes.state]}</p>}
      {changes?.state === "ready" && changes.files.length === 0 && <p className="p-3 text-xs text-muted-foreground">No changes in this working directory.</p>}

      {changes?.state === "ready" && changes.files.length > 0 && (
        <>
          <div className="max-h-[38%] shrink-0 space-y-0.5 overflow-y-auto border-b p-1.5" aria-label="Changed files">
            {changes.files.map((file) => <ChangedFileRow key={file.path} file={file} active={file.path === selected} onSelect={() => setSelected(file.path)} />)}
            {changes.truncated && <p className="px-2.5 py-1 text-[11px] text-muted-foreground">Showing the first {changes.files.length} files.</p>}
          </div>
          {selectedFile && (
            <div className="min-h-0 min-w-0 flex-1 overflow-y-auto p-2.5" aria-label="File diff">
              <div className="mb-2 break-all font-mono text-xs font-medium">{selectedFile.path}</div>
              {!selectedDiff && <p role="status" className="text-xs text-muted-foreground">Loading diff…</p>}
              {selectedDiff?.error && <p role="alert" className="text-xs text-destructive">{selectedDiff.error}</p>}
              {selectedDiff?.patch && (
                <div className="space-y-2">
                  {selectedDiff.patch.staged && <DiffBlock title="Staged" content={selectedDiff.patch.staged} />}
                  {selectedDiff.patch.unstaged && <DiffBlock title={selectedFile.index === "?" ? "Untracked" : "Working tree"} content={selectedDiff.patch.unstaged} />}
                  {!selectedDiff.patch.staged && !selectedDiff.patch.unstaged && <p className="text-xs text-muted-foreground">No diff to display. Refresh to check the latest changes.</p>}
                  {selectedDiff.patch.truncated && <p className="text-xs text-muted-foreground">This diff was shortened because it is too large.</p>}
                </div>
              )}
            </div>
          )}
        </>
      )}
    </div>
  );
}
