import { RefreshCw } from "lucide-react";
import type { UsageSummary, UsageTotals } from "@/client/types";
import { GlassButton } from "@/components/liquid-glass";
import { SECTION_CARD_CLASS } from "./settingsStyles";

export function UsageBreakdownTable({
  heading,
  groupLabel,
  rows,
}: {
  heading: string;
  groupLabel: string;
  rows: { key: string; label: string; totals: UsageTotals }[];
}) {
  const columns = [
    { label: "Calls", field: "calls" },
    { label: "Prompt", field: "prompt_tokens" },
    { label: "Completion", field: "completion_tokens" },
    { label: "Cached", field: "cached_tokens" },
    { label: "Total", field: "total_tokens" },
  ] as const;

  return (
    <section className={SECTION_CARD_CLASS}>
      <h3 className="text-base font-semibold text-foreground">{heading}</h3>
      {rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">No usage recorded.</p>
      ) : (
        <div className="overflow-x-auto">
          <table aria-label={heading} className="w-full text-sm">
            <thead className="border-b border-border/80 text-muted-foreground">
              <tr>
                <th scope="col" className="py-2 pr-3 text-left font-medium">
                  {groupLabel}
                </th>
                {columns.map(({ label, field }) => (
                  <th key={field} scope="col" className="py-2 pl-3 text-right font-medium">
                    {label}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-border/70">
              {rows.map(({ key, label, totals }) => (
                <tr key={key}>
                  <th
                    scope="row"
                    className="min-w-32 break-words py-2 pr-3 text-left font-medium text-foreground"
                  >
                    {label}
                  </th>
                  {columns.map(({ field }) => (
                    <td key={field} className="py-2 pl-3 text-right tabular-nums text-foreground">
                      {totals[field].toLocaleString()}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

export function UsageReport({ usage }: { usage: UsageSummary }) {
  const totals = usage.totals;
  if (totals.calls === 0) {
    return <p className="text-sm text-muted-foreground">No token usage recorded yet.</p>;
  }

  const kpis = [
    { label: "Total Tokens", value: totals.total_tokens },
    { label: "Prompt Tokens", value: totals.prompt_tokens },
    { label: "Completion Tokens", value: totals.completion_tokens },
    {
      label: "Cached Tokens",
      value: totals.cached_tokens,
      detail:
        totals.prompt_tokens > 0
          ? `${((totals.cached_tokens / totals.prompt_tokens) * 100).toFixed(1)}% cache hit rate`
          : undefined,
    },
    { label: "Total Calls", value: totals.calls },
  ];
  if (totals.cache_write_tokens > 0) {
    kpis.push({ label: "Cache Write Tokens", value: totals.cache_write_tokens });
  }

  return (
    <div className="space-y-4">
      <dl className="grid grid-cols-2 gap-3 md:grid-cols-3">
        {kpis.map(({ label, value, detail }) => (
          <div
            key={label}
            className="space-y-1 rounded-2xl border border-border/80 bg-card/95 p-4 shadow-xs"
          >
            <dt className="text-xs font-medium text-muted-foreground">{label}</dt>
            <dd className="text-xl font-semibold tabular-nums text-foreground">
              {value.toLocaleString()}
            </dd>
            {detail && <dd className="text-xs text-muted-foreground">{detail}</dd>}
          </div>
        ))}
      </dl>

      <UsageBreakdownTable
        heading="By Category"
        groupLabel="Category"
        rows={usage.by_category.map((row) => ({
          key: row.category,
          label: row.category,
          totals: row,
        }))}
      />
      <UsageBreakdownTable
        heading="By Model"
        groupLabel="Model"
        rows={usage.by_model.map((row) => ({
          key: row.model,
          label: row.model,
          totals: row,
        }))}
      />
      <UsageBreakdownTable
        heading="By Room"
        groupLabel="Room"
        rows={(usage.by_room ?? []).map((row) => ({
          key: row.room_id,
          label: row.room_title || row.room_id || "(Global)",
          totals: row,
        }))}
      />
    </div>
  );
}

export function UsageTab({
  usage,
  usageLoading,
  usageError,
  onRefresh,
}: {
  usage: UsageSummary | null;
  usageLoading: boolean;
  usageError: string;
  onRefresh: () => Promise<void>;
}) {
  return (
    <div className="space-y-4" aria-busy={usageLoading}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-lg font-semibold text-foreground">Token Usage</h2>
        <GlassButton
          type="button"
          size="sm"
          icon={
            <RefreshCw
              className={usageLoading ? "animate-spin" : undefined}
              aria-hidden="true"
            />
          }
          iconPosition="start"
          disabled={usageLoading}
          onClick={() => void onRefresh()}
        >
          Refresh Usage
        </GlassButton>
      </div>
      {usageError && (
        <p role="alert" className="text-sm text-destructive">
          {usageError}
        </p>
      )}
      {usageLoading && !usage && (
        <p role="status" className="text-sm text-muted-foreground">
          Loading usage…
        </p>
      )}
      {usage && <UsageReport usage={usage} />}
    </div>
  );
}
