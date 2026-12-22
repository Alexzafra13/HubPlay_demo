import { Badge, Spinner } from "@/components/common";

// OneClickCard is a radio-like card the operator clicks to apply a
// preset driver. Visual cue: active driver gets the accent border
// and a "actual" badge so picking the same one again is obviously a
// no-op.
export function OneClickCard({
  label,
  description,
  active,
  busy,
  disabled,
  onPick,
  t,
}: {
  label: string;
  description: string;
  active: boolean;
  busy: boolean;
  disabled: boolean;
  onPick: () => void;
  t: (key: string) => string;
}) {
  return (
    <button
      type="button"
      onClick={onPick}
      disabled={disabled || active}
      aria-pressed={active}
      className={[
        "flex flex-col items-start gap-1 rounded-(--radius-md) border p-4 text-left transition-colors",
        active
          ? "border-accent bg-accent/5"
          : "border-border bg-bg-card hover:border-accent/50 disabled:opacity-50",
      ].join(" ")}
    >
      <div className="flex w-full items-center justify-between">
        <span className="font-medium text-text-primary">{label}</span>
        {active && (
          <Badge variant="success">{t("admin.database.activeNow")}</Badge>
        )}
        {busy && <Spinner size="sm" />}
      </div>
      <p className="text-xs text-text-muted">{description}</p>
    </button>
  );
}
