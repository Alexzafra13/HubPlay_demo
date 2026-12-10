// ChannelPresetBar — "order like the TV" for a live-TV library.
//
// Public playlists rarely carry channel numbers, so the default order is
// the playlist's (alphabetical / by region). A preset applies a country's
// conventional numbering (Spain: La 1 → 1, La 2 → 2, Antena 3 → 3…).
// The backend previews every preset against the library, and the bar
// pre-selects the one that matches most channels, so it works for any
// playlist language without the admin having to pick a country first.

import { useCallback, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { ListOrdered } from "lucide-react";

import {
  useApplyChannelOrderPreset,
  useChannelOrderPresets,
} from "@/api/hooks";
import { Button, Spinner } from "@/components/common";
import type { ChannelPresetResult } from "@/api/types";

interface Props {
  libraryId: string;
  /** Called after a preset was saved so the editor can re-seed. */
  onApplied: () => void | Promise<void>;
}

function bestPreset(presets: ChannelPresetResult[]): ChannelPresetResult | undefined {
  let best: ChannelPresetResult | undefined;
  for (const p of presets) {
    if (p.matched.length > 0 && (!best || p.matched.length > best.matched.length)) {
      best = p;
    }
  }
  return best;
}

export function ChannelPresetBar({ libraryId, onApplied }: Props) {
  const { t } = useTranslation();
  const presetsQ = useChannelOrderPresets(libraryId);
  const apply = useApplyChannelOrderPreset();
  const [selected, setSelected] = useState<string | null>(null);
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null);

  const presets = useMemo(() => presetsQ.data ?? [], [presetsQ.data]);
  const best = bestPreset(presets);
  const code = selected ?? best?.code ?? presets[0]?.code ?? "";

  const handleApply = useCallback(async () => {
    const preset = presets.find((p) => p.code === code);
    if (!preset) return;
    const confirmMsg = t("admin.livetv.channelPreset.confirm", {
      name: preset.name,
      defaultValue:
        "¿Ordenar los canales como {{name}}? Se sustituye el orden actual (los canales ocultos siguen ocultos).",
    });
    if (!confirm(confirmMsg)) return;
    setMessage(null);
    try {
      const res = await apply.mutateAsync({ libraryId, preset: code });
      if (!res.applied) {
        setMessage({
          ok: false,
          text: t("admin.livetv.channelPreset.noMatch", {
            name: res.name,
            defaultValue: "Ningún canal de la lista coincide con {{name}}. No se ha cambiado nada.",
          }),
        });
        return;
      }
      await onApplied();
      void presetsQ.refetch();
      const placed = t("admin.livetv.channelPreset.applied", {
        name: res.name,
        count: res.matched.length,
        defaultValue: "Ordenado como {{name}}: {{count}} canales colocados en su número.",
      });
      const missing =
        res.missing.length > 0
          ? " " +
            t("admin.livetv.channelPreset.missing", {
              list: res.missing.join(", "),
              defaultValue: "No están en tu lista: {{list}}.",
            })
          : "";
      setMessage({ ok: true, text: placed + missing });
    } catch {
      setMessage({
        ok: false,
        text: t("admin.livetv.channelPreset.error", {
          defaultValue: "No se ha podido aplicar el orden. Inténtalo de nuevo.",
        }),
      });
    }
  }, [apply, code, libraryId, onApplied, presets, presetsQ, t]);

  if (presetsQ.isLoading || presets.length === 0) return null;

  return (
    <section className="flex min-w-0 flex-col gap-3 rounded-(--radius-md) border border-border bg-bg-elevated/40 p-3">
      <div className="min-w-0">
        <h3 className="text-sm font-semibold text-text-primary">
          {t("admin.livetv.channelPreset.title", { defaultValue: "Orden estándar" })}
        </h3>
        <p className="mt-0.5 text-xs text-text-muted">
          {t("admin.livetv.channelPreset.hint", {
            defaultValue:
              "Numera los canales como en la tele de tu país (La 1 en el 1, La 2 en el 2…). El resto va detrás y luego puedes retocarlo.",
          })}
        </p>
      </div>
      <div className="mt-auto flex min-w-0 flex-col gap-2 sm:flex-row sm:items-center">
        <select
          aria-label={t("admin.livetv.channelPreset.select", {
            defaultValue: "País del orden estándar",
          })}
          className="min-w-0 flex-1 rounded-md border border-border bg-bg-card px-2 py-1.5 text-sm"
          value={code}
          onChange={(e) => setSelected(e.target.value)}
        >
          {presets.map((p) => (
            <option key={p.code} value={p.code}>
              {p.name} · {p.matched.length}/{p.slots}
            </option>
          ))}
        </select>
        <Button
          variant="secondary"
          size="sm"
          onClick={handleApply}
          disabled={apply.isPending || !code}
          className="shrink-0"
        >
          {apply.isPending ? <Spinner size="sm" /> : <ListOrdered className="size-3.5" />}
          {t("admin.livetv.channelPreset.apply", { defaultValue: "Aplicar" })}
        </Button>
      </div>
      {message && (
        <p
          role="status"
          className={`text-xs ${message.ok ? "text-success" : "text-warning"}`}
        >
          {message.text}
        </p>
      )}
    </section>
  );
}
