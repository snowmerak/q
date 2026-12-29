import { useRef, useState, type ReactNode } from "react";
import { ChevronDown, Search } from "lucide-react";
import {
  Combobox, ComboboxContent, ComboboxEmpty, ComboboxInput, ComboboxItem,
  ComboboxLabel, ComboboxList, ComboboxTrigger,
} from "@ui-sdk/react/combobox";

interface SearchableSelectProps {
  id?: string;
  label?: ReactNode;
  className?: string;
  placeholder?: string;
  searchPlaceholder: string;
  value: string | null;
  selectedLabel: string;
  disabled?: boolean;
  options: { value: string; label: string }[];
  count: number;
  total: number;
  search: string;
  onSearch: (text: string) => void;
  onSelect: (value: string) => void;
  notice?: string;
  noMatches?: string;
}

const ROW = 40;
const HEIGHT = 320;
const OVERSCAN = 4;

export const SEARCH_THRESHOLD = 7;

export function SearchableSelect({
  id, label, className = "", placeholder, searchPlaceholder, value, selectedLabel, disabled, options, count, total,
  search, onSearch, onSelect, notice, noMatches = "No matches.",
}: SearchableSelectProps) {
  const [open, setOpen] = useState(false);
  const list = useRef<HTMLDivElement>(null);
  const [scrollTop, setScrollTop] = useState(0);

  function resetScroll() {
    if (list.current) list.current.scrollTop = 0;
    setScrollTop(0);
  }

  return (
    <Combobox<string>
      value={value}
      items={options}
      disabled={disabled}
      filter={false}
      autoHighlight
      open={open}
      query={open ? search : selectedLabel}
      onOpenChange={next => {
        setOpen(next);
        if (!next) onSearch("");
        resetScroll();
      }}
      onQueryChange={(text, details) => {
        if (details.reason === "input-change") {
          onSearch(text);
          resetScroll();
        }
      }}
      onValueChange={next => {
        // Only a choice commits a model. Clearing search or Escape keeps the saved value.
        if (next !== null) onSelect(next);
      }}
      onHighlight={(_, { index }) => {
        const el = list.current;
        if (!el || index < 0) return;
        const top = index * ROW;
        if (top < el.scrollTop) el.scrollTop = top;
        else if (top + ROW > el.scrollTop + el.clientHeight) el.scrollTop = top + ROW - el.clientHeight;
      }}
    >
      {/* Match the label gap in GlassSelect when the form supplies an external label. */}
      <div className={`${label ? "flex min-w-0 flex-col gap-2" : "min-w-0 pt-2"} ${className}`}>
        {label && <ComboboxLabel className="text-sm font-medium text-foreground">{label}</ComboboxLabel>}
        <div className="relative min-w-0">
          <Search aria-hidden="true" className="pointer-events-none absolute left-4 top-4 size-4 text-muted-foreground" />
          <ComboboxInput
            id={id}
            aria-label={!id && !label ? searchPlaceholder : undefined}
            placeholder={!open && placeholder ? placeholder : searchPlaceholder}
            title={selectedLabel || undefined}
            onFocus={e => e.currentTarget.select()}
            className={`h-12 w-full min-w-0 truncate rounded-full border border-border bg-background pl-10 text-[15px] font-medium outline-none placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-40 ${search.trim() ? "pr-32" : "pr-20"}`}
          />
          <span aria-hidden="true" className="pointer-events-none absolute inset-y-0 right-10 flex items-center text-xs tabular-nums text-muted-foreground">
            {search.trim() ? count + " / " : ""}{total}
          </span>
          <ComboboxTrigger
            aria-label={typeof label === "string" ? "Show " + label : "Show options"}
            className="absolute inset-y-0 right-0 grid w-10 place-items-center rounded-full text-muted-foreground"
          >
            <ChevronDown aria-hidden="true" className="size-4" />
          </ComboboxTrigger>
        </div>
      </div>
      <ComboboxContent sideOffset={6} collisionPadding={10}
        className="z-50 w-[var(--anchor-width)] max-w-[calc(100vw-20px)] [--list-height:var(--available-height)] rounded-2xl border border-border bg-popover p-1.5 text-popover-foreground shadow-xl">
        {notice && <div className="px-3 py-2 text-xs text-muted-foreground">{notice}</div>}
        <ComboboxEmpty className="px-3 py-2 text-sm text-muted-foreground empty:hidden">{noMatches}</ComboboxEmpty>
        <ComboboxList
          ref={list}
          onScroll={event => setScrollTop(event.currentTarget.scrollTop)}
          style={{ maxHeight: `min(${HEIGHT}px, 40dvh, calc(var(--list-height, 100dvh) - 1rem))` }}
          className="overflow-y-auto overscroll-contain rounded-xl outline-none"
        >
          {() => {
            // Keep keyboard navigation and accessible positions tied to the full result set.
            const start = Math.max(0, Math.floor(scrollTop / ROW) - OVERSCAN);
            const end = Math.ceil((scrollTop + HEIGHT) / ROW) + OVERSCAN;
            return (
              <div className="relative" style={{ height: options.length * ROW }}>
                {options.slice(start, end).map(({ value, label }, offset) => (
                  <ComboboxItem
                    key={value}
                    value={value}
                    label={label}
                    index={start + offset}
                    title={label}
                    style={{ top: (start + offset) * ROW, height: ROW }}
                    className="absolute inset-x-0 flex cursor-pointer items-center rounded-xl px-3 text-sm data-[highlighted]:bg-accent data-[selected]:font-semibold"
                  >
                    <span className="min-w-0 truncate">{label}</span>
                  </ComboboxItem>
                ))}
              </div>
            );
          }}
        </ComboboxList>
      </ComboboxContent>
    </Combobox>
  );
}
