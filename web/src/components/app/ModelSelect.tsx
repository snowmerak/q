import { useMemo, useState, type ReactNode } from "react";
import { SEARCH_THRESHOLD, SearchableSelect } from "@/components/liquid-glass/searchable-select";
import { GlassButton } from "@/components/liquid-glass";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import { GlassSelect } from "@/components/liquid-glass/glass-select";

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

  const { choices, selectedLabel } = useMemo(() => {
    const labels = new Map<string, string>();
    for (const { id, label } of options) {
      if (!id || labels.has(id)) continue;
      // Some catalogs already include the ID alongside context or protocol details.
      labels.set(id, !label || label === id ? id : label.includes(id) ? label : `${label} (${id})`);
    }
    const choices = Array.from(labels, ([value, label]) => ({ value, label }));
    const selectedLabel = value
      ? labels.get(value) ?? `${value} (configured)`
      : allowEmpty ? emptyLabel : "";
    if (value && !labels.has(value)) choices.unshift({ value, label: selectedLabel });
    return { choices, selectedLabel };
  }, [options, value, allowEmpty, emptyLabel]);

  const searchable = choices.length + (allowEmpty ? 2 : 1) > SEARCH_THRESHOLD;
  const query = searchable ? filterText.trim().toLowerCase() : "";
  const matches = query ? choices.filter(item => item.label.toLowerCase().includes(query)) : choices;
  const items = [...matches];
  if (!query) {
    if (allowEmpty) items.unshift({ value: EMPTY_SENTINEL, label: emptyLabel });
    items.push({ value: CUSTOM_SENTINEL, label: "Custom model ID…" });
  }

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

  const mappedValue = value || (allowEmpty ? EMPTY_SENTINEL : null);
  const select = (next: string | null) => {
    if (next === CUSTOM_SENTINEL) {
      setCustomMode(true);
    } else {
      const selected = next === EMPTY_SENTINEL || next === null ? "" : next;
      if (selected !== value) onChange(selected);
    }
  };

  // The glass menu fits seven rows. Longer catalogs need a searchable list.
  if (searchable) {
    const custom = filterText.trim();
    const suggestCustom = custom !== "" && matches.length === 0;
    return (
      <SearchableSelect
        searchPlaceholder="Search provider or model…"
        id={id}
        label={label}
        value={mappedValue}
        selectedLabel={selectedLabel}
        disabled={disabled}
        options={suggestCustom ? [{ value: custom, label: custom }] : items}
        count={matches.length}
        total={choices.length}
        search={filterText}
        onSearch={setFilterText}
        onSelect={select}
        notice={suggestCustom ? "Use custom model ID" : undefined}
      />
    );
  }
  return (
    <GlassSelect
      id={id}
      label={label ?? <span className="sr-only">Model</span>}
      options={items}
      value={mappedValue}
      disabled={disabled}
      placeholder={allowEmpty ? emptyLabel : "Select a model…"}
      onValueChange={select}
      className="w-full"
    />
  );
}
