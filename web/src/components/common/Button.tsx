import type { ButtonHTMLAttributes, ReactNode, Ref } from "react";
import { HubGlass } from "@/components/liquid-glass/HubGlass";

type ButtonVariant = "primary" | "secondary" | "ghost" | "danger";
type ButtonSize = "sm" | "md" | "lg";

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: ButtonSize;
  isLoading?: boolean;
  fullWidth?: boolean;
  children: ReactNode;
  // React 19: `ref` viaja como prop normal en componentes función — ya
  // no necesita `forwardRef`. Lo declaramos explícitamente para que
  // los call sites (DialogTrigger, animaciones que necesitan el nodo)
  // conserven el contrato de antes.
  ref?: Ref<HTMLButtonElement>;
}

// Píldoras, como los botones de la ficha. El principal es cristal teñido
// del acento, igual que "Reproducir".
const variantStyles: Record<ButtonVariant, string> = {
  primary: "bg-accent text-white",
  secondary:
    "bg-bg-elevated hover:bg-bg-card text-text-primary border border-border",
  ghost: "hover:bg-bg-elevated text-text-secondary hover:text-text-primary",
  danger: "bg-error/10 text-error hover:bg-error/20",
};

const sizeStyles: Record<ButtonSize, string> = {
  sm: "px-3 py-1.5 text-xs gap-1.5",
  md: "px-4 py-2 text-sm gap-2",
  lg: "px-6 py-2.5 text-base gap-2.5",
};

function Button({
  variant = "primary",
  size = "md",
  isLoading = false,
  disabled = false,
  fullWidth = false,
  children,
  className = "",
  ref,
  ...props
}: ButtonProps) {
  return (
    <button
      ref={ref}
      data-glass-host={variant === "primary" ? "" : undefined}
      disabled={disabled || isLoading}
      className={[
        "inline-flex items-center justify-center font-medium",
        "relative rounded-full transition-colors duration-150",
        "focus-visible:outline-2 focus-visible:outline-accent focus-visible:outline-offset-2",
        "disabled:opacity-50 disabled:pointer-events-none",
        "cursor-pointer",
        variantStyles[variant],
        sizeStyles[size],
        fullWidth ? "w-full" : "",
        className,
      ]
        .filter(Boolean)
        .join(" ")}
      {...props}
    >
      {variant === "primary" && <HubGlass material="tinted" />}
      {isLoading && (
        <svg
          className="animate-spin size-4 shrink-0"
          viewBox="0 0 24 24"
          fill="none"
        >
          <circle
            className="opacity-25"
            cx="12"
            cy="12"
            r="10"
            stroke="currentColor"
            strokeWidth="3"
          />
          <path
            className="opacity-75"
            fill="currentColor"
            d="M4 12a8 8 0 018-8v4a4 4 0 00-4 4H4z"
          />
        </svg>
      )}
      {children}
    </button>
  );
}

export { Button };
