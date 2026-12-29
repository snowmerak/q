import { Select, SelectContent, SelectItem, SelectLabel, SelectList, SelectTrigger, SelectValue } from '@ui-sdk/react/select'
import { useState, type CSSProperties, type ReactNode } from 'react'

import type { GlassTempo } from './engine'
import { GlassPopupAnchor, GlassPopupSurface, useGlassPopup } from './glass-popup'
import { SEARCH_THRESHOLD, SearchableSelect } from './searchable-select'

export type GlassSelectOption = { value: string; label: ReactNode; disabled?: boolean }

export type GlassSelectProps = {
  id?: string
  label: ReactNode
  options: GlassSelectOption[]
  value?: string | null
  defaultValue?: string | null
  onValueChange?: (value: string | null) => void
  placeholder?: string
  disabled?: boolean
  name?: string
  /** `quick`: it opens in 250 ms and shuts in 200 (Emil Kowalski's timings for a list that opens), the same motion played faster. Default: the page's tempo (`setGlassTempo`), else `default`, the time it was made with. */
  tempo?: GlassTempo
  className?: string
}

type TextOption = { value: string; label: string }

export function GlassSelect(props: GlassSelectProps) {
  const { options, value, name } = props
  // Preserve native form submission, rich labels and per-option disabled states.
  if (options.length > SEARCH_THRESHOLD && value !== undefined && !name &&
      options.every((o): o is TextOption => typeof o.label === 'string' && !o.disabled)) {
    return <LongSelect {...props} value={value} options={options} />
  }
  return <PopupSelect {...props} />
}

function LongSelect({ id, options, value, label, placeholder, disabled, className, onValueChange }:
  Omit<GlassSelectProps, 'options' | 'value'> & { options: TextOption[]; value: string | null }) {
  const [search, setSearch] = useState('')
  const query = search.trim().toLowerCase()
  const matches = query ? options.filter(o => o.label.toLowerCase().includes(query)) : options
  return (
    <SearchableSelect
      id={id}
      label={label}
      className={className ?? 'w-64'}
      value={value}
      selectedLabel={options.find(o => o.value === value)?.label ?? ''}
      placeholder={placeholder}
      searchPlaceholder="Search…"
      disabled={disabled}
      options={matches}
      count={matches.length}
      total={options.length}
      search={search}
      onSearch={setSearch}
      onSelect={next => onValueChange?.(next)}
    />
  )
}

function PopupSelect({ id, label, options, value, defaultValue, onValueChange, placeholder, disabled, name, tempo, className = '' }: GlassSelectProps) {
  const popup = useGlassPopup({ matchWidth: true, tempo })
  const controlled = value !== undefined ? { value } : {}
  const initial = defaultValue !== undefined ? { defaultValue } : {}

  return (
    <Select
      {...controlled}
      {...initial}
      onValueChange={(next: unknown) => onValueChange?.((next as string | null) ?? null)}
      placeholder={placeholder}
      disabled={disabled}
      name={name}
    >
      <div className={`flex min-w-0 w-64 max-w-full flex-col gap-2 ${className}`}>
        <SelectLabel className="text-sm font-medium text-neutral-900 dark:text-white">{label}</SelectLabel>
        <SelectTrigger
          id={id}
          data-glass-host=""
          className="flex h-12 w-full cursor-pointer items-center justify-between rounded-full border border-black/10 bg-white/60 pr-4 pl-5 text-[15px] font-medium text-neutral-900 outline-none select-none focus-visible:ring-2 focus-visible:ring-[#3291FF] focus-visible:ring-offset-2 disabled:cursor-not-allowed disabled:opacity-40 dark:border-white/15 dark:bg-white/10 dark:text-white data-[glass-tone=dark]:text-white data-[glass-tone=light]:text-neutral-900"
        >
          <GlassPopupAnchor popup={popup} />
          <SelectValue className="min-w-0 truncate text-left" />
          <svg aria-hidden viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" className="size-4 shrink-0 opacity-60">
            <path d="m6 9 6 6 6-6" />
          </svg>
        </SelectTrigger>
      </div>
      <SelectContent
        data-glass-popup=""
        data-glass-skip=""
        sideOffset={12}
        className="w-[var(--anchor-width)] max-w-[calc(100vw-1rem)] [--list-height:var(--available-height)] rounded-3xl p-1.5 text-[15px] text-neutral-900 outline-none dark:text-white data-[glass-tone=dark]:text-white data-[glass-tone=light]:text-neutral-900"
      >
        <GlassPopupSurface popup={popup} />
        <SelectList className="max-h-[min(18rem,calc(var(--list-height,100dvh)-1rem))] overflow-y-auto overscroll-contain rounded-[18px] outline-none">
          {options.map((o, i) => (
            <SelectItem
              key={o.value}
              value={o.value}
              disabled={o.disabled}
              style={{ '--glass-i': i } as CSSProperties}
              className="relative flex min-h-10 cursor-pointer items-center rounded-2xl px-3.5 py-2 font-medium leading-5 whitespace-normal [overflow-wrap:anywhere] outline-none select-none data-[disabled]:cursor-not-allowed data-[disabled]:opacity-40 data-[highlighted]:bg-black/8 data-[selected]:font-semibold dark:data-[highlighted]:bg-white/12"
            >
              {o.label}
            </SelectItem>
          ))}
        </SelectList>
      </SelectContent>
    </Select>
  )
}

export default GlassSelect
