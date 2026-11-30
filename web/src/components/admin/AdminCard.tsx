import type { ReactNode } from "react";

// Shared admin building blocks (see the admin redesign notes in
// docs/memory/project-status.md): AdminBlock for a titled area inside
// a page, AdminCard for a settings group, DangerZone for destructive
// or rarely-needed operations.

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

/**
 * AdminCard — the one container for a settings group (Vercel /
 * Stripe settings pattern): title + one-line description, the content,
 * and an optional footer bar with a hint on the left and the action
 * on the right. Every settings page uses it so they all read alike.
 */
export function AdminCard({
  title,
  description,
  children,
  footerHint,
  footerActions,
  aside,
  id,
}: {
  title: string;
  /** Right of the title — a switch or a status. */
  aside?: ReactNode;
  description?: ReactNode;
  children?: ReactNode;
  footerHint?: ReactNode;
  footerActions?: ReactNode;
  id?: string;
}) {
  const hasFooter = footerHint || footerActions;
  return (
    <section
      id={id}
      className="min-w-0 overflow-hidden rounded-[--radius-md] border border-border bg-bg-card"
    >
      <div className="px-4 py-4 sm:px-5">
        <div className="flex items-start justify-between gap-4">
          <div className="min-w-0">
            <h2 className="text-[15px] font-semibold text-text-primary">{title}</h2>
            {description ? (
              <p className="mt-1 text-sm text-text-muted">{description}</p>
            ) : null}
          </div>
          {aside ? <div className="shrink-0">{aside}</div> : null}
        </div>
        {children ? <div className="mt-4 min-w-0">{children}</div> : null}
      </div>
      {hasFooter ? (
        <div className="flex flex-col gap-2 border-t border-border bg-bg-elevated/40 px-4 py-2.5 text-sm sm:flex-row sm:items-center sm:justify-between sm:px-5">
          <div className="min-w-0 text-xs text-text-muted">{footerHint}</div>
          {footerActions ? (
            <div className="flex shrink-0 flex-wrap gap-2 sm:justify-end">{footerActions}</div>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}

/**
 * DangerZone — GitHub's pattern: destructive or rarely-needed
 * operations live together at the bottom of the page, folded by
 * default and outlined in red so they never sit next to everyday
 * actions.
 */
export function DangerZone({
  title,
  description,
  children,
  defaultOpen = false,
}: {
  title: string;
  description?: string;
  children: ReactNode;
  defaultOpen?: boolean;
}) {
  return (
    <details
      open={defaultOpen}
      className="group min-w-0 rounded-[--radius-md] border border-error/30 bg-error/[0.03]"
    >
      <summary className="flex cursor-pointer list-none items-center justify-between gap-3 px-4 py-3 sm:px-5 [&::-webkit-details-marker]:hidden">
        <span className="min-w-0">
          <span className="block text-[15px] font-semibold text-error">{title}</span>
          {description ? (
            <span className="mt-0.5 block text-sm text-text-muted">{description}</span>
          ) : null}
        </span>
        <span
          aria-hidden="true"
          className="shrink-0 text-text-muted transition-transform group-open:rotate-180"
        >
          ▾
        </span>
      </summary>
      <div className="flex min-w-0 flex-col gap-4 border-t border-error/20 px-4 py-4 sm:px-5">
        {children}
      </div>
    </details>
  );
}
