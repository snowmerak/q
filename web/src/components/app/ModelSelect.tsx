import { useMemo, useState, type ReactNode } from "react";
import { Search } from "lucide-react";
import { GlassButton } from "@/components/liquid-glass";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import { GlassSelect, type GlassSelectOption } from "@/components/liquid-glass/glass-select";

export interface ModelSelectOption {
  id: string;
  label?: string;
}

interface ModelSelectProps {
  id?: string;
  label?: ReactNode;
  value: string;
  onChange: (value: string) => void;
  options: ModelSelectOption[];
  emptyLabel?: string;
  allowEmpty?: boolean;
  customPlaceholder?: string;
  disabled?: boolean;
}

const EMPTY_SENTINEL = "__q_empty_model__";
const CUSTOM_SENTINEL = "__q_custom_model_id__";

export function ModelSelect({
  id,
  label,
  value,
  onChange,
  options,
  emptyLabel = "— Not configured —",
  allowEmpty = true,
  customPlaceholder = "provider/model-id",
  disabled = false,
}: ModelSelectProps) {
  const [customMode, setCustomMode] = useState(false);
  const [filterText, setFilterText] = useState("");

  const { uniqueOptions, hasCurrent } = useMemo(() => {
    const list: ModelSelectOption[] = [];
    const seen = new Set<string>();
    for (const opt of options) {
      if (!opt.id || seen.has(opt.id)) continue;
      seen.add(opt.id);
      list.push(opt);
    }
    return {
      uniqueOptions: list,
      hasCurrent: value !== "" && !seen.has(value),
    };
  }, [options, value]);

  const selectOptions = useMemo<GlassSelectOption[]>(() => {
    const query = filterText.trim().toLowerCase();
    const filtered = query
      ? uniqueOptions.filter(
          (opt) =>
            opt.id.toLowerCase().includes(query) ||
            (opt.label?.toLowerCase().includes(query) ?? false),
        )
      : uniqueOptions;

    const items: GlassSelectOption[] = [];
    if (allowEmpty) {
      items.push({ value: EMPTY_SENTINEL, label: emptyLabel });
    }
    if (hasCurrent) {
      items.push({ value, label: `${value} (configured)` });
    }
    for (const opt of filtered) {
      items.push({
        value: opt.id,
        label: opt.label && opt.label !== opt.id ? `${opt.label} (${opt.id})` : opt.id,
      });
    }
    items.push({ value: CUSTOM_SENTINEL, label: "Custom model ID…" });
    return items;
  }, [allowEmpty, emptyLabel, filterText, hasCurrent, uniqueOptions, value]);

  if (customMode) {
    return (
      <div className="flex min-w-0 flex-col gap-2">
        {label ? <span className="text-sm font-medium text-foreground">{label}</span> : null}
        <div className="flex items-center gap-2">
          <GlassInput
            id={id}
            size="sm"
            value={value}
            disabled={disabled}
            onValueChange={(next) => onChange(next)}
            placeholder={customPlaceholder}
            className="w-full flex-1"
          />
          <GlassButton
            type="button"
            size="sm"
            disabled={disabled}
            onClick={() => setCustomMode(false)}
          >
            List
          </GlassButton>
        </div>
      </div>
    );
  }

  const mappedValue = value === "" ? (allowEmpty ? EMPTY_SENTINEL : null) : value;

  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <GlassSelect
        label={label ?? <span className="sr-only">Model</span>}
        options={selectOptions}
        value={mappedValue}
        disabled={disabled}
        placeholder={allowEmpty ? emptyLabel : "Select a model…"}
        onValueChange={(next) => {
          if (next === CUSTOM_SENTINEL) {
            setCustomMode(true);
            return;
          }
          if (next === EMPTY_SENTINEL || next === null) {
            onChange("");
            return;
          }
          onChange(next);
        }}
        className="w-full"
      />
      {uniqueOptions.length > 10 && (
        <GlassInput
          size="sm"
          start={<Search className="h-3.5 w-3.5" aria-hidden="true" />}
          value={filterText}
          disabled={disabled}
          onValueChange={setFilterText}
          placeholder="Filter models…"
          aria-label={typeof label === "string" ? `Filter ${label}` : "Filter models"}
          className="w-full"
        />
      )}
    </div>
  );
}
