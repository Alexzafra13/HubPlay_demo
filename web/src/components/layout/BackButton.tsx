import { ChevronLeft } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useLocation, useNavigate } from "react-router";
import { HubGlass } from "@/components/liquid-glass/HubGlass";

// Móvil, fuera de las pestañas principales: volver, en cristal y en el sitio
// del logo, como en iOS. Es el único "volver" de la pantalla; en
// administración llega hasta lg, que es donde aparece la barra lateral.
export function BackButton() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const inAdmin = pathname === "/admin" || pathname.startsWith("/admin/");

  // Sin historial dentro de la app (enlace directo) se sube un nivel: de una
  // sección de administración a su lista, y de lo demás a inicio.
  const goBack = () => {
    const idx = (window.history.state as { idx?: number } | null)?.idx ?? 0;
    if (idx > 0) void navigate(-1);
    else void navigate(pathname.startsWith("/admin/") ? "/admin" : "/");
  };

  return (
    <button
      type="button"
      onClick={goBack}
      data-glass-host=""
      className={`relative flex size-10 flex-shrink-0 items-center justify-center rounded-full border border-white/15 bg-white/10 text-white ${
        inAdmin ? "lg:hidden" : "md:hidden"
      }`}
      aria-label={t("common.back")}
    >
      <HubGlass tint={0.3} />
      <ChevronLeft className="size-6" strokeWidth={2} />
    </button>
  );
}
