import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { findAdminSection, type AdminSectionId } from "./adminNav";

// Every admin page opens the same way: title, one plain sentence, and
// the page's primary actions on the right. Title and sentence come from
// adminNav so the menu and the page can never disagree.
export function AdminPageHeader({
  section,
  actions,
  flush = false,
}: {
  section: AdminSectionId;
  actions?: ReactNode;
  /** No bottom margin — for pages that already space children with a
   *  flex gap. */
  flush?: boolean;
}) {
  const { t } = useTranslation();
  const s = findAdminSection(section);
  return (
    <header
      className={`${flush ? "" : "mb-6 "}flex flex-col gap-3 border-b border-border pb-5 sm:flex-row sm:items-end sm:justify-between`}
    >
      <div className="min-w-0">
        <h1 className="text-2xl font-semibold tracking-tight text-text-primary">
          {t(s.labelKey, { defaultValue: s.label })}
        </h1>
        <p className="mt-1 text-sm text-text-secondary">
          {t(s.descriptionKey, { defaultValue: s.description })}
        </p>
      </div>
      {actions ? <div className="flex shrink-0 flex-wrap gap-2">{actions}</div> : null}
    </header>
  );
}

/** A titled block inside a page: plain heading + optional hint, no
 *  icon tile, no card. Separated from the previous block by space. */
export function AdminBlock({
  title,
  hint,
  actions,
  children,
}: {
  title: string;
  hint?: string;
  actions?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="mt-10 first:mt-0">
      <div className="mb-3 flex flex-col gap-2 sm:flex-row sm:items-end sm:justify-between">
        <div className="min-w-0">
          <h2 className="text-base font-semibold text-text-primary">{title}</h2>
          {hint ? <p className="mt-0.5 text-sm text-text-muted">{hint}</p> : null}
        </div>
        {actions ? <div className="flex shrink-0 gap-2">{actions}</div> : null}
      </div>
      {children}
    </section>
  );
}
