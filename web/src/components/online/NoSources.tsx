import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import type { DropReason, OnlineStreams } from "@/api/types";

// Orden en que se explican: lo que el usuario puede arreglar, primero.
const REASONS: DropReason[] = [
  "language",
  "torrents_off",
  "not_cached",
  "few_seeders",
  "no_disk",
  "wrong_language",
  "unplayable",
];

// Por qué no hay ninguna fuente: no es lo mismo que el add-on no tenga
// el título que tenerlo y quitarlo todo un filtro (un episodio con 47
// torrents salía "ninguna fuente" con los torrents apagados).
export function NoSources({
  streams,
  isAdmin,
  onAnyLang,
  onRetry,
}: {
  streams?: OnlineStreams;
  isAdmin: boolean;
  /** Ver también las que quita el filtro de idiomas. */
  onAnyLang: () => void;
  onRetry: () => void;
}) {
  const { t } = useTranslation();
  const found = streams?.found ?? 0;
  const failed = streams?.failed ?? [];
  const reasons = REASONS.filter((r) => (streams?.dropped[r] ?? 0) > 0);
  return (
    <div className="flex max-w-sm flex-col items-center gap-3 px-6 text-center">
      {found === 0 && failed.length > 0 ? (
        <p className="text-sm text-white/80">{t("online.addonFailed", { addon: failed.join(", ") })}</p>
      ) : found === 0 ? (
        <p className="text-sm text-white/80">{t("online.noSources")}</p>
      ) : (
        <>
          <p className="text-sm text-white/80">{t("online.noneUsable", { count: found })}</p>
          <ul className="flex flex-col gap-1 text-xs text-white/60">
            {reasons.map((r) => (
              <li key={r}>{t(`online.dropped.${r}`, { count: streams?.dropped[r] })}</li>
            ))}
          </ul>
        </>
      )}
      <div className="flex flex-wrap justify-center gap-2">
        {reasons.includes("language") && (
          <button
            type="button"
            onClick={onAnyLang}
            className="rounded-full bg-white px-4 py-2 text-sm font-semibold text-black hover:bg-white/85"
          >
            {t("online.anyLanguage")}
          </button>
        )}
        {failed.length > 0 && (
          <button
            type="button"
            onClick={onRetry}
            className="rounded-full bg-white/15 px-4 py-2 text-sm font-semibold text-white hover:bg-white/25"
          >
            {t("common.retry", { defaultValue: "Reintentar" })}
          </button>
        )}
      </div>
      {isAdmin && (reasons.includes("torrents_off") || found === 0) && (
        <Link to="/admin/sources" className="text-sm text-accent hover:underline">
          {reasons.includes("torrents_off") ? t("online.openSources") : t("online.addSource")}
        </Link>
      )}
    </div>
  );
}
