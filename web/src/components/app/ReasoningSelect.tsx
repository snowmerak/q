import type { ReactNode } from "react";
import type { ModelInfo } from "@/client/types";
import { GlassSelect, type GlassSelectOption } from "@/components/liquid-glass/glass-select";
import {
  findDiscoveredModel,
  reasoningCapabilitySummary,
  reasoningOptions,
  reconcileReasoningEffort,
} from "@/lib/reasoning";

export {
  findDiscoveredModel,
  reasoningCapabilitySummary,
  reasoningOptions,
  reconcileReasoningEffort,
};

interface ReasoningSelectProps {
  id?: string;
  label?: ReactNode;
  modelId: string;
  models: ModelInfo[];
  value: string;
  onChange: (value: string) => void;
  emptyLabel?: string;
  showHint?: boolean;
}

const DEFAULT_EFFORT_SENTINEL = "__q_default_effort__";

export function ReasoningSelect({
  id,
  label,
  modelId,
  models,
  value,
  onChange,
  emptyLabel = "Provider default",
  showHint = true,
}: ReasoningSelectProps) {
  const options = reasoningOptions(modelId, value, models);
  const discovered = findDiscoveredModel(modelId, models);
  const defaultEffort = discovered?.capabilities?.reasoning?.default_effort;
  const disabled = !modelId.trim() || (options.length === 0 && !value.trim());
  const hint = showHint ? reasoningCapabilitySummary(modelId, models) : null;

  const selectOptions: GlassSelectOption[] = [
    { value: DEFAULT_EFFORT_SENTINEL, label: emptyLabel },
    ...options.map((effort) => ({
      value: effort,
      label: defaultEffort === effort ? `${effort} (default)` : effort,
    })),
  ];

  return (
    <div className="min-w-0">
      <GlassSelect
        id={id}
        label={label ?? <span className="sr-only">Reasoning effort</span>}
        options={selectOptions}
        value={value === "" ? DEFAULT_EFFORT_SENTINEL : value}
        disabled={disabled}
        onValueChange={(next) => {
          onChange(next === null || next === DEFAULT_EFFORT_SENTINEL ? "" : next);
        }}
        className="w-full"
      />
      {hint && <p className="mt-1.5 text-[11px] text-muted-foreground">{hint}</p>}
    </div>
  );
}
