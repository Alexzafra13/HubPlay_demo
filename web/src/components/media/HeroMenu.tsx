import { useTranslation } from "react-i18next";
import { GlassMenu } from "@/components/common/GlassMenu";
import type { HeroMenuItem } from "./HeroSection";

const KEBAB = (
  <span className="inline-flex">
    <svg className="size-5" viewBox="0 0 24 24" fill="currentColor" aria-hidden>
      <circle cx="12" cy="5" r="1.5" />
      <circle cx="12" cy="12" r="1.5" />
      <circle cx="12" cy="19" r="1.5" />
    </svg>
  </span>
);

/** "Más opciones" de la ficha: menú de cristal sobre el botón redondo. */
export function HeroMenu({ items }: { items: HeroMenuItem[] }) {
  const { t } = useTranslation();
  return (
    <GlassMenu
      label={t("common.moreOptions")}
      trigger={KEBAB}
      triggerClassName="relative flex size-12 shrink-0 cursor-pointer items-center justify-center rounded-full border border-white/20 bg-black/40 text-white md:size-11"
      items={items.map((it) => ({
        label: it.label,
        icon: it.icon,
        danger: it.variant === "danger",
        disabled: it.disabled,
        hint: it.hint,
        onSelect: it.onClick,
      }))}
    />
  );
}
