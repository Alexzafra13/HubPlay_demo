// KebabMenu — botón `⋮` con un menú de acciones (tarjetas y filas de
// admin). El menú es el de cristal común (GlassMenu). Las filas pueden
// ir en rojo (`danger`), desactivadas o con una línea de ayuda (`hint`)
// cuando la acción no se entiende solo con el nombre.

import { MoreVertical } from "lucide-react";
import { GlassMenu } from "./GlassMenu";

export interface KebabMenuItem {
  label: string;
  onClick: () => void;
  danger?: boolean;
  disabled?: boolean;
  hint?: string;
  /** Optional icon rendered to the left of the label. Pass a
   *  lucide-react component (without instantiation) so the menu
   *  can size it consistently. */
  icon?: React.ComponentType<{ className?: string }>;
  /** When true, the item is dropped from the rendered menu
   *  entirely. Useful for callsites computing conditional arrays
   *  inline — a single field is cleaner than `.filter(Boolean)`
   *  ceremony at every call. */
  hidden?: boolean;
}

interface KebabMenuProps {
  items: KebabMenuItem[];
  /** Aria label for the trigger button. Required because the
   *  visible icon alone doesn't carry meaning for screen readers. */
  ariaLabel: string;
}

export function KebabMenu({ items, ariaLabel }: KebabMenuProps) {
  // Los ocultos no se pintan; los desactivados sí, para que la fila
  // muestre que la acción existe aunque aquí no se pueda usar.
  const visible = items.filter((it) => !it.hidden);
  if (visible.length === 0) return null;

  return (
    <GlassMenu
      label={ariaLabel}
      prefer="bottom"
      trigger={<MoreVertical className="size-4" />}
      triggerClassName="relative inline-flex size-9 items-center justify-center rounded-full text-text-muted transition-colors hover:bg-bg-hover hover:text-text-primary focus:outline-none focus-visible:ring-2 focus-visible:ring-accent"
      items={visible.map((it) => ({
        label: it.label,
        hint: it.hint,
        danger: it.danger,
        disabled: it.disabled,
        icon: it.icon && <it.icon className="size-4" />,
        onSelect: it.onClick,
      }))}
    />
  );
}
