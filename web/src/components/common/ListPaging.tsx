import { ChevronLeft, ChevronRight } from "lucide-react";
import { useTranslation } from "react-i18next";

import { Button } from "./Button";

// Shared paging controls so every long admin list reads the same:
//   <Pager>    — numbered pages for server-paged tables.
//   <ShowMore> — "Mostrar 25 más" for lists that grow in place.

export function Pager({
  offset,
  pageSize,
  total,
  onPage,
}: {
  offset: number;
  pageSize: number;
  total: number;
  /** Called with the new offset. */
  onPage: (offset: number) => void;
}) {
  const { t } = useTranslation();
  if (total <= 0) return null;
  const page = Math.floor(offset / pageSize) + 1;
  const pages = Math.max(1, Math.ceil(total / pageSize));
  const from = offset + 1;
  const to = Math.min(offset + pageSize, total);
  return (
    <nav
      aria-label={t("common.pagination", { defaultValue: "Paginación" })}
      className="flex items-center justify-between gap-3 text-sm text-text-muted"
    >
      <span className="tabular-nums">
        {t("common.showingRange", {
          defaultValue: "{{from}}–{{to}} de {{total}}",
          from,
          to,
          total,
        })}
      </span>
      {pages > 1 && (
        <div className="flex items-center gap-1">
          <Button
            variant="ghost"
            size="sm"
            onClick={() => onPage(Math.max(0, offset - pageSize))}
            disabled={page <= 1}
            aria-label={t("common.previousPage", { defaultValue: "Página anterior" })}
          >
            <ChevronLeft className="size-4" aria-hidden="true" />
          </Button>
          <span className="min-w-[5.5rem] text-center tabular-nums">
            {t("common.pageOf", {
              defaultValue: "Página {{page}} de {{pages}}",
              page,
              pages,
            })}
          </span>
          <Button
            variant="ghost"
            size="sm"
            onClick={() => onPage(offset + pageSize)}
            disabled={page >= pages}
            aria-label={t("common.nextPage", { defaultValue: "Página siguiente" })}
          >
            <ChevronRight className="size-4" aria-hidden="true" />
          </Button>
        </div>
      )}
    </nav>
  );
}

export function ShowMore({
  shown,
  total,
  step,
  onMore,
}: {
  shown: number;
  total: number;
  step: number;
  onMore: () => void;
}) {
  const { t } = useTranslation();
  const remaining = Math.max(0, total - shown);
  return (
    <div className="flex flex-col items-center gap-2 py-3 text-sm text-text-muted sm:flex-row sm:justify-between">
      <span className="tabular-nums">
        {t("common.shownOf", {
          defaultValue: "{{shown}} de {{total}}",
          shown: Math.min(shown, total),
          total,
        })}
      </span>
      {remaining > 0 && (
        <Button variant="secondary" size="sm" onClick={onMore}>
          {t("common.showMoreCount", {
            defaultValue: "Mostrar {{count}} más",
            count: Math.min(step, remaining),
          })}
        </Button>
      )}
    </div>
  );
}
