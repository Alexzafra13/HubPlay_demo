import { useEffect } from "react";
import { useBarTitle } from "@/store/barTitle";

// Publica `title` en la barra mientras `el` (el título del hero) está
// escondido bajo ella o por encima. Al desmontar la barra se queda sin
// título.
export function useTitleInBar(el: HTMLElement | null, title: string) {
  const setTitle = useBarTitle((s) => s.setTitle);

  useEffect(() => {
    if (!el) return;
    const bar = parseFloat(
      getComputedStyle(document.documentElement).getPropertyValue("--topbar-height"),
    ) || 0;
    const io = new IntersectionObserver(
      ([entry]) => {
        // Fuera de vista por arriba (no por abajo): ya lo hemos pasado.
        const passed = !entry.isIntersecting && entry.boundingClientRect.top < bar;
        setTitle(passed ? title : null);
      },
      { rootMargin: `-${bar}px 0px 0px 0px` },
    );
    io.observe(el);
    return () => {
      io.disconnect();
      setTitle(null);
    };
  }, [el, title, setTitle]);
}
