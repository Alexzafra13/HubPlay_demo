import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Clapperboard, LayoutGrid, Sparkles, Smile, Tv } from "lucide-react";
import { usePreviewHubTVChannel, useSaveHubTVChannel } from "@/api/hooks";
import type { HubTVChannel, HubTVPreviewDay, HubTVTemplate } from "@/api/types";
import { Button, Input, Modal } from "@/components/common";
import { GlassSelect } from "@/components/common/GlassSelect";
import { GlassSwitch } from "@/components/common/GlassToggle";
import { clockLabel } from "@/components/hubtv/broadcast";
import { ContentPicker } from "./ContentPicker";
import { BREAKS, COLORS, TEMPLATES, breakOf, switchTemplate, type Break } from "./presets";

// Crear o editar un canal de HubPlay TV en tres pasos: plantilla,
// contenido y ajustes. Antes de guardar se puede ver la semana que
// saldría (sin guardar nada).

const ICONS: Record<HubTVTemplate, typeof Tv> = {
  cinema: Clapperboard,
  series: Tv,
  general: LayoutGrid,
  thematic: Sparkles,
  kids: Smile,
};

type Step = 0 | 1 | 2 | "preview";

function Field({ label, hint, children }: { label: string; hint?: string; children: React.ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-4 py-2">
      <div className="min-w-0">
        <p className="text-sm font-medium text-white">{label}</p>
        {hint && <p className="text-xs text-text-secondary">{hint}</p>}
      </div>
      {children}
    </div>
  );
}

function Preview({ days }: { days: HubTVPreviewDay[] }) {
  const { t, i18n } = useTranslation();
  const [day, setDay] = useState(0);
  const d = days[day];
  return (
    <div className="flex flex-col gap-3">
      <div role="tablist" className="flex gap-1 overflow-x-auto [scrollbar-width:none]">
        {days.map((x, i) => (
          <button
            key={x.date}
            role="tab"
            aria-selected={i === day}
            type="button"
            onClick={() => setDay(i)}
            className={`shrink-0 rounded-full px-3 py-1.5 text-sm capitalize ${i === day ? "bg-white text-black" : "text-text-secondary hover:text-white"}`}
          >
            {new Date(`${x.date}T12:00:00`).toLocaleDateString(i18n.language, { weekday: "short", day: "numeric" })}
          </button>
        ))}
      </div>
      <ol className="flex max-h-[50vh] flex-col overflow-y-auto">
        {d?.slots.map((s) => (
          <li key={s.start} className="flex items-baseline gap-3 py-1.5 text-sm">
            <span className="w-12 shrink-0 font-semibold tabular-nums text-white">{clockLabel(s.start, i18n.language)}</span>
            {s.kind === "filler" ? (
              <span className="text-text-muted">{t("admin.hubtv.continuity")}</span>
            ) : (
              <span className="min-w-0 truncate text-white">
                {s.title}
                {s.subtitle && <span className="text-text-secondary"> · {s.subtitle}</span>}
              </span>
            )}
          </li>
        ))}
      </ol>
    </div>
  );
}

export function ChannelWizard({ initial, onClose }: { initial: HubTVChannel; onClose: () => void }) {
  const { t } = useTranslation();
  const [step, setStep] = useState<Step>(initial.id ? 2 : 0);
  const [c, setC] = useState<HubTVChannel>(initial);
  const save = useSaveHubTVChannel();
  const preview = usePreviewHubTVChannel();
  const set = (patch: Partial<HubTVChannel>) => setC((x) => ({ ...x, ...patch }));
  const setOpt = (patch: Partial<HubTVChannel["options"]>) => setC((x) => ({ ...x, options: { ...x.options, ...patch } }));

  const titles = [t("admin.hubtv.steps.template"), t("admin.hubtv.steps.content"), t("admin.hubtv.steps.settings")];
  const title = step === "preview" ? t("admin.hubtv.preview") : `${titles[step]} · ${step + 1}/3`;

  const submit = () => save.mutate(c, { onSuccess: onClose });

  return (
    <Modal isOpen onClose={onClose} title={title} size="lg">
      <div className="flex flex-col gap-5">
        {step === 0 && (
          <div className="grid gap-3 sm:grid-cols-2">
            {TEMPLATES.map((tpl) => {
              const Icon = ICONS[tpl];
              const on = c.template === tpl;
              return (
                <button
                  key={tpl}
                  type="button"
                  aria-pressed={on}
                  onClick={() => setC((x) => switchTemplate(x, tpl))}
                  className={`flex gap-3 rounded-xl p-4 text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent ${
                    on ? "bg-accent/15 ring-2 ring-accent" : "bg-white/[0.04] ring-1 ring-white/10 hover:bg-white/[0.08]"
                  }`}
                >
                  <Icon className={`mt-0.5 size-5 shrink-0 ${on ? "text-accent" : "text-text-secondary"}`} />
                  <span>
                    <span className="block font-semibold text-white">{t(`admin.hubtv.templates.${tpl}.name`)}</span>
                    <span className="block text-sm text-text-secondary">{t(`admin.hubtv.templates.${tpl}.desc`)}</span>
                  </span>
                </button>
              );
            })}
          </div>
        )}

        {step === 1 && <ContentPicker content={c.content} onChange={(content) => set({ content })} />}

        {step === 2 && (
          <div className="flex flex-col divide-y divide-white/5">
            <div className="flex flex-col gap-3 pb-3 sm:flex-row">
              <label className="flex flex-1 flex-col gap-1 text-sm text-text-secondary">
                {t("admin.hubtv.name")}
                <Input value={c.name} onChange={(e) => set({ name: e.target.value })} />
              </label>
              <label className="flex w-28 flex-col gap-1 text-sm text-text-secondary">
                {t("admin.hubtv.number")}
                <span className="flex items-center gap-1.5">
                  <span className="text-base tabular-nums" aria-hidden>0-</span>
                  <Input type="number" min={1} value={c.number} onChange={(e) => set({ number: Number(e.target.value) || 0 })} />
                </span>
              </label>
            </div>
            <Field label={t("admin.hubtv.color")}>
              <div className="flex gap-2">
                {COLORS.map((col) => (
                  <button
                    key={col}
                    type="button"
                    aria-label={col}
                    aria-pressed={c.color === col}
                    onClick={() => set({ color: col })}
                    className={`size-7 rounded-full transition-transform ${c.color === col ? "scale-110 ring-2 ring-white ring-offset-2 ring-offset-bg-card" : ""}`}
                    style={{ backgroundColor: col }}
                  />
                ))}
              </div>
            </Field>
            <Field label={t("admin.hubtv.options.advance")} hint={t("admin.hubtv.options.advanceHint")}>
              <GlassSwitch checked={c.options.advance_episodes} onChange={(v) => setOpt({ advance_episodes: v })} aria-label={t("admin.hubtv.options.advance")} />
            </Field>
            <Field label={t("admin.hubtv.options.noRepeat")} hint={t("admin.hubtv.options.noRepeatHint")}>
              <GlassSelect
                label={t("admin.hubtv.options.noRepeat")}
                value={String(c.options.no_repeat_days)}
                onChange={(v) => setOpt({ no_repeat_days: Number(v) })}
                options={[0, 7, 14, 30].map((n) => ({ value: String(n), label: n === 0 ? t("admin.hubtv.options.noLimit") : t("admin.hubtv.options.days", { count: n }) }))}
              />
            </Field>
            <Field label={t("admin.hubtv.options.onTheHour")} hint={t("admin.hubtv.options.onTheHourHint")}>
              <GlassSwitch checked={c.options.on_the_hour} onChange={(v) => setOpt({ on_the_hour: v })} aria-label={t("admin.hubtv.options.onTheHour")} />
            </Field>
            <Field label={t("admin.hubtv.options.trailers")} hint={t("admin.hubtv.options.trailersHint")}>
              <GlassSelect
                label={t("admin.hubtv.options.trailers")}
                value={breakOf(c.options)}
                onChange={(v) => setOpt(BREAKS[v as Break])}
                options={Object.keys(BREAKS).map((b) => ({ value: b, label: t(`admin.hubtv.options.breaks.${b}`) }))}
              />
            </Field>
            <Field label={t("admin.hubtv.enabled")} hint={t("admin.hubtv.enabledHint")}>
              <GlassSwitch checked={c.enabled} onChange={(v) => set({ enabled: v })} aria-label={t("admin.hubtv.enabled")} />
            </Field>
          </div>
        )}

        {step === "preview" && preview.data && <Preview days={preview.data} />}

        {(save.isError || preview.isError) && <p className="text-sm text-error">{t("admin.hubtv.error")}</p>}

        <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
          <Button
            variant="ghost"
            onClick={() => (step === "preview" ? setStep(2) : step === 0 ? onClose() : setStep((step - 1) as Step))}
          >
            {step === 0 ? t("common.cancel") : t("common.back")}
          </Button>
          <div className="flex gap-2">
            {step === 2 && (
              <Button
                variant="secondary"
                isLoading={preview.isPending}
                disabled={!c.name.trim()}
                onClick={() => preview.mutate(c, { onSuccess: () => setStep("preview") })}
              >
                {t("admin.hubtv.seeWeek")}
              </Button>
            )}
            {step === 2 || step === "preview" ? (
              <Button isLoading={save.isPending} disabled={!c.name.trim()} onClick={submit}>
                {t("common.save")}
              </Button>
            ) : (
              <Button onClick={() => setStep((step + 1) as Step)}>{t("admin.hubtv.next")}</Button>
            )}
          </div>
        </div>
      </div>
    </Modal>
  );
}
