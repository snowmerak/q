import { Save } from "lucide-react";
import { GLASS_PRIMARY_CLASS } from "@/components/app/glassStyles";
import { GlassActionButton } from "@/components/liquid-glass";
import { PILL_MUTED_CLASS, SECTION_CARD_CLASS, TEXTAREA_CLASS } from "./settingsStyles";

export function RawJsonTab({
  rawJson,
  rawJsonDirty,
  onChangeRawJson,
  onApplyRawJson,
}: {
  rawJson: string;
  rawJsonDirty: boolean;
  onChangeRawJson: (next: string) => void;
  onApplyRawJson: () => Promise<void>;
}) {
  return (
    <section className={SECTION_CARD_CLASS}>
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h2 className="text-base font-semibold text-foreground">Raw config.json Editor</h2>
          <p className="mt-0.5 text-xs text-muted-foreground">
            Inspect or edit the full JSON document directly. Secret values remain in environment variables (
            <code>*_env</code>).
          </p>
        </div>
        {rawJsonDirty && <span className={PILL_MUTED_CLASS}>Unsaved JSON edits</span>}
      </div>

      <textarea
        aria-label="Raw config.json"
        className={`${TEXTAREA_CLASS} min-h-[420px]`}
        value={rawJson}
        onChange={(e) => onChangeRawJson(e.target.value)}
      />

      <div className="flex justify-end">
        <GlassActionButton
          type="button"
          material="tinted"
          icon={<Save aria-hidden="true" />}
          pendingLabel="Applying…"
          successLabel="Applied"
          errorLabel="Apply failed"
          resetAfter={1800}
          className={GLASS_PRIMARY_CLASS}
          onAction={onApplyRawJson}
        >
          Apply Raw JSON
        </GlassActionButton>
      </div>
    </section>
  );
}
