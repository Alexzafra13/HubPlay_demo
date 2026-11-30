// SectionHeader — block heading inside admin pages: plain title + a
// short subhead, optional trailing slot. The icon-in-a-tinted-square
// it used to draw was dropped in the admin redesign (it repeated on
// every block and read as template chrome); `icon` is still accepted
// so existing call sites keep compiling. Cheap consistency mechanism: every section on every admin
// page reads with the same rhythm regardless of what's inside.
//
// Lives under components/admin/ rather than common/ because the
// shape (icon left, subtle subhead, no card chrome) is admin-
// specific — the public surfaces use a different heading style.

import type { ComponentType, ReactNode } from "react";

interface SectionHeaderProps {
  icon?: ComponentType<{ className?: string }>;
  title: string;
  subtitle?: string;
  /** Optional right-aligned content (totals, status pills, count
   *  badges). Sits on the same baseline as the title so it reads
   *  as a metadata caption, not as a separate widget. */
  trailing?: ReactNode;
}

export function SectionHeader({
  title,
  subtitle,
  trailing,
}: SectionHeaderProps) {
  return (
    <header className="flex items-end gap-3">
      <div className="flex-1 min-w-0">
        <h2 className="text-base font-semibold text-text-primary">{title}</h2>
        {subtitle && (
          <p className="mt-0.5 text-sm text-text-muted">{subtitle}</p>
        )}
      </div>
      {trailing && <div className="flex-none">{trailing}</div>}
    </header>
  );
}
