import { useState } from "react";
import { ArrowDown, ArrowUp, ChevronDown, Plus, Search, Trash2 } from "lucide-react";
import type { ConfigView, ModelCandidateConfig, ModelInfo } from "@/client/types";
import {
  Combobox, ComboboxContent, ComboboxEmpty, ComboboxInput,
  ComboboxLabel, ComboboxList, ComboboxTrigger,
} from "@ui-sdk/react/combobox";
import { ReasoningSelect } from "@/components/app/ReasoningSelect";
import { GlassButton } from "@/components/liquid-glass";
import { INNER_PANEL_CLASS, INPUT_CLASS, LABEL_CLASS, SECTION_CARD_CLASS } from "./settingsStyles";

function CandidateModel({ label, value, options, reserved, onChange }: {
  label: string;
  value: string;
  options: string[];
  reserved: Set<string>;
  onChange: (value: string) => void;
}) {
  const [search, setSearch] = useState("");
  const custom = search.trim();
  const query = custom.toLowerCase();
  const matches = query ? options.filter(id => id.toLowerCase().includes(query)) : options;
  const allowCustom = !matches.length && /^[^/\s]+\/\S+$/.test(custom)
    && !custom.startsWith("group:") && !reserved.has(custom);
  const items = allowCustom ? [custom] : matches;

  return <Combobox<string> value={value || null} items={items} filter={false} autoHighlight
    onQueryChange={(text, details) => setSearch(details.reason === "input-change" ? text : "")}
    onOpenChange={open => { if (!open) setSearch(""); }}
    onValueChange={next => { if (next !== value) onChange(next ?? ""); }}>
    <div className="flex min-w-0 flex-col gap-2">
      <ComboboxLabel className="flex items-center gap-2 text-sm font-medium text-foreground">
        {label}
        <span aria-hidden="true" className="text-xs tabular-nums text-muted-foreground">
          {query ? matches.length + " / " : ""}{options.length}
        </span>
      </ComboboxLabel>
      <div className="relative min-w-0">
        <Search aria-hidden="true" className="pointer-events-none absolute left-4 top-4 size-4 text-muted-foreground" />
        <ComboboxInput placeholder="Search provider or model…" title={value || undefined}
          onFocus={e => e.currentTarget.select()}
          className="h-12 w-full min-w-0 truncate rounded-full border border-border bg-background pl-10 pr-11 text-[15px] font-medium outline-none placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring" />
        <ComboboxTrigger aria-label={"Show " + label} className="absolute inset-y-0 right-0 grid w-11 place-items-center rounded-full text-muted-foreground">
          <ChevronDown aria-hidden="true" className="size-4" />
        </ComboboxTrigger>
      </div>
    </div>
    <ComboboxContent sideOffset={6} collisionPadding={10}
      className="z-50 w-[var(--anchor-width)] max-w-[calc(100vw-20px)] rounded-2xl border border-border bg-popover p-1.5 text-popover-foreground shadow-xl">
      {allowCustom && <div className="px-3 py-2 text-xs text-muted-foreground">Use custom model ID</div>}
      <ComboboxEmpty className="px-3 py-2 text-sm text-muted-foreground empty:hidden">
        {reserved.has(custom) ? "Already in this group." : "No matches. Enter a custom provider/model ID."}
      </ComboboxEmpty>
      <ComboboxList className="max-h-[min(20rem,40dvh)] overflow-y-auto overscroll-contain rounded-xl outline-none [&_[role=option]]:cursor-pointer [&_[role=option]]:rounded-xl [&_[role=option]]:px-3 [&_[role=option]]:py-2 [&_[role=option]]:text-sm [&_[role=option]]:[overflow-wrap:anywhere] [&_[data-highlighted]]:bg-accent [&_[data-selected]]:font-semibold" />
    </ComboboxContent>
  </Combobox>;
}

export function ModelGroups({ cfg, models, onChange }: {
  cfg: ConfigView;
  models: ModelInfo[];
  onChange: (next: ConfigView) => void;
}) {
  const [draft, setDraft] = useState("");
  const groups = cfg.llm.model_groups ?? {};
  const name = draft.trim();
  const taken = Object.hasOwn(groups, name);
  const valid = /^[a-zA-Z0-9_-][a-zA-Z0-9._-]{0,63}$/.test(name);
  const options = models.filter(m => !m.id.startsWith("group:")).map(m => m.id);

  const update = (key: string, candidates: ModelCandidateConfig[]) => {
    const next = { ...groups, [key]: { candidates } };
    if (!candidates.length) delete next[key];
    onChange({ ...cfg, llm: { ...cfg.llm, model_groups: Object.keys(next).length ? next : undefined } });
  };

  return <section className={SECTION_CARD_CLASS}>
    <div>
      <h2 className="text-base font-semibold text-foreground">Fallback Groups</h2>
      <p className="mt-0.5 text-xs text-muted-foreground">
        Use group:name as a model. Q tries the next model on timeout or HTTP 5xx until streaming begins.
      </p>
    </div>
    <div className="flex flex-wrap items-end gap-2">
      <label className="min-w-40 flex-1 space-y-1">
        <span className={LABEL_CLASS}>Group name</span>
        <input className={INPUT_CLASS} placeholder="heavy" maxLength={64} value={draft}
          onChange={e => setDraft(e.target.value)} />
      </label>
      <GlassButton type="button" size="sm" className="h-9!" disabled={!valid || taken} onClick={() => {
        update(name, [{ model: "" }]);
        setDraft("");
      }}><Plus className="size-4" /> Add group</GlassButton>
    </div>
    {name && (!valid || taken) && <p className="text-xs text-destructive">
      {taken ? "Group name already in use." : "Use letters, digits, underscores, hyphens or internal dots."}
    </p>}
    {Object.entries(groups).map(([key, { candidates }]) => {
      const id = "group:" + key;
      const assigned = Object.values(cfg.llm.roles).includes(id);
      const move = (from: number, to: number) => {
        const next = [...candidates];
        [next[from], next[to]] = [next[to], next[from]];
        update(key, next);
      };
      return <div key={key} className={`@container ${INNER_PANEL_CLASS}`}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <code className="min-w-0 break-all text-sm font-medium">{id}</code>
          <GlassButton type="button" size="sm" disabled={assigned} onClick={() => update(key, [])}>
            Remove group
          </GlassButton>
        </div>
        {assigned && <p className="text-xs text-muted-foreground">Change the default role assignment before removing this group.</p>}
        {candidates.map((candidate, index) => {
          const reserved = new Set(candidates.filter((_, i) => i !== index).map(c => c.model));
          const edit = (patch: Partial<ModelCandidateConfig>) =>
            update(key, candidates.map((c, i) => i === index ? { ...c, ...patch } : c));
          return <div key={index} className="grid grid-cols-[minmax(0,1fr)_6rem] items-end gap-3 border-t border-border/60 pt-3 @min-[42rem]:grid-cols-[minmax(0,2.4fr)_minmax(9rem,1fr)_6rem_auto]">
            <div className="col-span-full min-w-0 @min-[42rem]:col-span-1">
              <CandidateModel label={index === 0 ? "Primary model" : "Fallback " + index}
                options={options.filter(o => !reserved.has(o))} reserved={reserved}
                value={candidate.model}
                onChange={model => edit({ model, reasoning_effort: undefined })} />
            </div>
            <div className="min-w-0">
              <ReasoningSelect label="Reasoning" showHint={false} modelId={candidate.model}
                models={models} value={candidate.reasoning_effort ?? ""} emptyLabel="Inherit"
                onChange={effort => edit({ reasoning_effort: effort || undefined })} />
            </div>
            <label className="flex min-w-0 flex-col gap-2">
              <span className="text-sm font-medium text-foreground">Timeout</span>
              <input className="h-12 min-w-0 rounded-full border border-border bg-background px-3 text-center text-sm placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring" placeholder="No limit" value={candidate.timeout ?? ""}
                onChange={e => edit({ timeout: e.target.value || undefined })} />
            </label>
            <div className="col-span-full flex h-12 items-center justify-end gap-1 @min-[42rem]:col-span-1">
              <GlassButton type="button" size="md" className="w-10 px-0!" aria-label="Move earlier" disabled={index === 0}
                onClick={() => move(index, index - 1)}><ArrowUp className="size-4" /></GlassButton>
              <GlassButton type="button" size="md" className="w-10 px-0!" aria-label="Move later" disabled={index === candidates.length - 1}
                onClick={() => move(index, index + 1)}><ArrowDown className="size-4" /></GlassButton>
              <GlassButton type="button" size="md" className="w-10 px-0!" aria-label="Remove candidate" disabled={candidates.length === 1}
                onClick={() => update(key, candidates.filter((_, i) => i !== index))}><Trash2 className="size-4" /></GlassButton>
            </div>
          </div>;
        })}
        <GlassButton type="button" size="sm" disabled={candidates.some(c => !c.model)}
          onClick={() => update(key, [...candidates, { model: "" }])}>Add fallback</GlassButton>
      </div>;
    })}
  </section>;
}
