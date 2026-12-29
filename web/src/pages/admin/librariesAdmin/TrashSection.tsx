import { useTranslation } from "react-i18next";
import { useRestoreFromTrash, useTrash } from "@/api/hooks";
import { Button } from "@/components/common";
import { GlassPanel } from "@/components/common/GlassPanel";
import { formatBytes } from "@/utils/formatBytes";

/** Películas borradas que aún se pueden recuperar. Sin ninguna, no sale. */
export function TrashSection() {
  const { t, i18n } = useTranslation();
  const { data: entries } = useTrash();
  const restore = useRestoreFromTrash();
  if (!entries?.length) return null;

  return (
    <section className="flex flex-col gap-2" aria-labelledby="trash-title">
      <h2 id="trash-title" className="text-sm font-semibold text-text-primary">
        {t("admin.libraries.trash.title")}
      </h2>
      <p className="text-[13px] text-text-muted">{t("admin.libraries.trash.hint")}</p>
      {restore.isError && (
        <p role="alert" className="text-[13px] text-error">
          {t("admin.libraries.trash.restoreFailed")}
        </p>
      )}
      <ul className="flex flex-col gap-2">
        {entries.map((entry) => (
          <li key={entry.id}>
            <GlassPanel>
              <div className="flex items-center gap-4 px-4 py-3">
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm text-text-primary">{entry.title}</p>
                  <p className="truncate text-[13px] text-text-muted" title={entry.path}>
                    {formatBytes(entry.size)} ·{" "}
                    {t("admin.libraries.trash.purgeAt", {
                      date: new Date(entry.purge_at).toLocaleDateString(i18n.language),
                    })}
                  </p>
                </div>
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={restore.isPending}
                  aria-label={t("admin.libraries.trash.restoreTitle", { title: entry.title })}
                  onClick={() => restore.mutate(entry.id)}
                >
                  {t("admin.libraries.trash.restore")}
                </Button>
              </div>
            </GlassPanel>
          </li>
        ))}
      </ul>
    </section>
  );
}
