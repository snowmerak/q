import { useCallback, useEffect, useState } from "react";
import { BookOpen, Search, Sparkles, Trash2 } from "lucide-react";
import type { QClient } from "@/client/api";
import type { KnowledgeDoc, KnowledgeHit, SkillSummary } from "@/client/types";
import { GLASS_PRIMARY_CLASS } from "@/components/app/glassStyles";
import { GlassActionButton, GlassButton, GlassTabs } from "@/components/liquid-glass";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import { toast } from "@/components/liquid-glass/glass-toast";
import { DeleteEntityDialog } from "@/features/characters/components/DeleteEntityDialog";
import type { KnowledgeTab } from "@/lib/route";

export function KnowledgeWorkspace({
  client,
  routeTab = "docs",
  onSelectTab,
}: {
  client: QClient;
  routeTab?: KnowledgeTab;
  onSelectTab: (tab: KnowledgeTab) => void;
}) {
  const [docs, setDocs] = useState<KnowledgeDoc[]>([]);
  const [skills, setSkills] = useState<SkillSummary[]>([]);
  const [hits, setHits] = useState<KnowledgeHit[]>([]);
  const [searchQuery, setSearchQuery] = useState("");
  const [searching, setSearching] = useState(false);
  const [title, setTitle] = useState("");
  const [scope, setScope] = useState("global");
  const [content, setContent] = useState("");
  const [errorMsg, setErrorMsg] = useState("");
  const [deleteTarget, setDeleteTarget] = useState<KnowledgeDoc | null>(null);

  useEffect(() => {
    let active = true;
    void Promise.all([client.listKnowledge(), client.listSkills()])
      .then(([dRes, sRes]) => {
        if (!active) return;
        setDocs(dRes.items);
        setSkills(sRes.items);
        setErrorMsg("");
      })
      .catch((err) => {
        if (!active) return;
        setErrorMsg(err instanceof Error ? err.message : "Failed to load knowledge/skills");
      });
    return () => {
      active = false;
    };
  }, [client]);

  const reloadAll = useCallback(async () => {
    try {
      const [dRes, sRes] = await Promise.all([client.listKnowledge(), client.listSkills()]);
      setDocs(dRes.items);
      setSkills(sRes.items);
      setErrorMsg("");
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to load knowledge/skills");
    }
  }, [client]);

  const handleCreateDoc = async () => {
    if (!title.trim() || !content.trim()) {
      throw new Error("Title and content are required.");
    }
    setErrorMsg("");
    try {
      await client.createKnowledge({
        scope: scope.trim() || "global",
        title: title.trim(),
        content: content.trim(),
      });
      setTitle("");
      setContent("");
      await reloadAll();
      toast.success("Document indexed.");
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Create failed";
      setErrorMsg(msg);
      toast.error(msg);
      throw err;
    }
  };

  const handleSearch = async () => {
    if (!searchQuery.trim()) return;
    setErrorMsg("");
    setSearching(true);
    try {
      const res = await client.searchKnowledge({
        query: searchQuery.trim(),
        mode: "hybrid",
        limit: 12,
      });
      setHits(res.hits);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Search failed";
      setErrorMsg(msg);
      toast.error(msg);
    } finally {
      setSearching(false);
    }
  };

  return (
    <div className="flex-1 overflow-auto p-6">
      <div className="mx-auto flex min-h-full max-w-5xl flex-col gap-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-xl font-semibold tracking-tight">Knowledge &amp; Agent Skills</h1>
            <p className="text-sm text-muted-foreground">
              Manage reference documents chunked into hybrid search and inspect loaded SKILL.md
              modules.
            </p>
          </div>
          <GlassTabs<KnowledgeTab>
            aria-label="Knowledge sections"
            size="sm"
            value={routeTab}
            onValueChange={onSelectTab}
            options={[
              { value: "docs", label: `Knowledge Docs (${docs.length})` },
              { value: "search", label: "Search Test" },
              { value: "skills", label: `Agent Skills (${skills.length})` },
            ]}
          />
        </div>

        {errorMsg && (
          <div className="flex items-center justify-between gap-2 rounded-xl border border-destructive/40 bg-destructive/10 px-4 py-2.5 text-xs text-destructive">
            <span>{errorMsg}</span>
            <button
              type="button"
              className="underline cursor-pointer"
              onClick={() => setErrorMsg("")}
            >
              Dismiss
            </button>
          </div>
        )}

        {routeTab === "docs" && (
          <div className="space-y-5">
            <div className="rounded-2xl border border-border bg-card/95 p-5 shadow-xs space-y-3">
              <div>
                <h2 className="text-base font-semibold">Add Knowledge Document</h2>
                <p className="text-sm text-muted-foreground">
                  Documents are automatically chunked and queued into index_outbox for BM25/vector
                  search.
                </p>
              </div>
              <div className="grid gap-3 md:grid-cols-2">
                <div className="space-y-1.5">
                  <label htmlFor="kd-title" className="text-sm font-medium">
                    Title
                  </label>
                  <GlassInput
                    id="kd-title"
                    size="sm"
                    value={title}
                    onValueChange={setTitle}
                    placeholder="World Lore / Ops Runbook"
                    className="w-full"
                  />
                </div>
                <div className="space-y-1.5">
                  <label htmlFor="kd-scope" className="text-sm font-medium">
                    Scope
                  </label>
                  <GlassInput
                    id="kd-scope"
                    size="sm"
                    value={scope}
                    onValueChange={setScope}
                    placeholder="global"
                    className="w-full"
                  />
                </div>
              </div>
              <div className="space-y-1.5">
                <label htmlFor="kd-content" className="text-sm font-medium">
                  Content
                </label>
                <textarea
                  id="kd-content"
                  value={content}
                  onChange={(e) => setContent(e.target.value)}
                  placeholder="Paste markdown or reference notes…"
                  className="flex min-h-[110px] w-full rounded-xl border border-input bg-background px-3 py-2 text-sm shadow-xs outline-none placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring"
                />
              </div>
              <div className="flex justify-end">
                <GlassActionButton
                  material="tinted"
                  disabled={!title.trim() || !content.trim()}
                  pendingLabel="Indexing…"
                  successLabel="Indexed"
                  errorLabel="Retry"
                  resetAfter={1200}
                  onAction={handleCreateDoc}
                  className={GLASS_PRIMARY_CLASS}
                >
                  Add Document
                </GlassActionButton>
              </div>
            </div>

            <div className="space-y-2.5">
              {docs.map((d) => (
                <div
                  key={d.id}
                  className="rounded-2xl border border-border bg-card/95 p-4 shadow-xs"
                >
                  <div className="flex items-start justify-between gap-4">
                    <div className="min-w-0 space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <BookOpen className="h-4 w-4 shrink-0 text-primary" aria-hidden="true" />
                        <span className="text-sm font-semibold">{d.title}</span>
                        <span className="inline-flex items-center rounded-full bg-secondary px-2 py-0.5 text-[11px] font-medium text-secondary-foreground">
                          {d.scope}
                        </span>
                        <span className="inline-flex items-center rounded-full border border-border px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
                          rev {d.revision}
                        </span>
                      </div>
                      <p className="line-clamp-2 whitespace-pre-wrap text-xs text-muted-foreground">
                        {d.content}
                      </p>
                    </div>
                    <GlassButton
                      type="button"
                      size="sm"
                      aria-label={`Delete ${d.title}`}
                      onClick={() => setDeleteTarget(d)}
                      className="h-8 w-8 shrink-0 px-0 text-destructive"
                    >
                      <Trash2 className="h-4 w-4" aria-hidden="true" />
                    </GlassButton>
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}

        {routeTab === "search" && (
          <div className="space-y-4">
            <div className="flex items-center gap-2">
              <GlassInput
                size="sm"
                start={<Search className="h-3.5 w-3.5" aria-hidden="true" />}
                value={searchQuery}
                onValueChange={setSearchQuery}
                placeholder="Query knowledge index…"
                aria-label="Query knowledge index"
                onKeyDown={(e) => {
                  if (e.key === "Enter") void handleSearch();
                }}
                className="w-full flex-1"
              />
              <GlassButton
                type="button"
                size="sm"
                material="tinted"
                icon={<Search aria-hidden="true" />}
                iconPosition="start"
                disabled={searching || !searchQuery.trim()}
                onClick={() => void handleSearch()}
                className={GLASS_PRIMARY_CLASS}
              >
                {searching ? "Searching…" : "Search"}
              </GlassButton>
            </div>
            <div className="space-y-2.5">
              {hits.map((h) => (
                <div
                  key={h.chunk_id}
                  className="space-y-1.5 rounded-2xl border border-border bg-card/95 p-4 text-xs shadow-xs"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="text-sm font-semibold">{h.doc_title}</span>
                    <div className="flex items-center gap-2">
                      <span className="inline-flex items-center rounded-full bg-secondary px-2 py-0.5 text-[11px] font-medium text-secondary-foreground">
                        {h.scope}
                      </span>
                      <span className="inline-flex items-center rounded-full border border-border px-2 py-0.5 font-mono text-[11px] font-medium text-muted-foreground">
                        score {h.score.toFixed(3)}
                      </span>
                    </div>
                  </div>
                  <div className="whitespace-pre-wrap text-muted-foreground">{h.text}</div>
                </div>
              ))}
            </div>
          </div>
        )}

        {routeTab === "skills" && (
          <div className="space-y-3">
            {skills.length === 0 ? (
              <div className="rounded-2xl border border-border bg-card/95 p-6 text-sm text-muted-foreground shadow-xs">
                No Agent Skills found in <code>&lt;data-dir&gt;/skills/*/SKILL.md</code>.
              </div>
            ) : (
              skills.map((s) => (
                <div
                  key={s.name}
                  className="rounded-2xl border border-border bg-card/95 p-4 shadow-xs"
                >
                  <div className="flex items-center gap-2 text-sm font-semibold">
                    <Sparkles className="h-4 w-4 text-primary" aria-hidden="true" />
                    <span>{s.name}</span>
                  </div>
                  <p className="mt-1 text-xs text-muted-foreground">{s.description}</p>
                  <div className="mt-1 font-mono text-[11px] text-muted-foreground">{s.path}</div>
                </div>
              ))
            )}
          </div>
        )}
      </div>

      <DeleteEntityDialog
        open={Boolean(deleteTarget)}
        title="Delete Knowledge Document"
        description={
          deleteTarget
            ? `Delete “${deleteTarget.title}”? Its indexed chunks will be removed from hybrid search.`
            : ""
        }
        slideLabel="Slide to delete document"
        errorFallback="Delete failed"
        onClose={() => setDeleteTarget(null)}
        onConfirm={async () => {
          if (!deleteTarget) return;
          await client.deleteKnowledge(deleteTarget.id);
          setDeleteTarget(null);
          await reloadAll();
          toast.success("Document deleted");
        }}
      />
    </div>
  );
}
