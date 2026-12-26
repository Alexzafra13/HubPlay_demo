import { useEffect, useLayoutEffect, useRef } from "react";
import { subscribeSse } from "./eventBus";

/**
 * Llama a `onEvent` con los datos de cada aviso de ese tipo que manda el
 * servidor. Todos van por la misma conexión (`/events`: los del servidor y
 * los de quien mira), porque el navegador solo abre seis por servidor entre
 * todas las pestañas y el vídeo también las necesita.
 */
export function useEventStream<T = Record<string, unknown>>(
  type: string,
  onEvent: (data: T) => void,
  enabled = true,
) {
  // En una ref: un `onEvent` nuevo en cada render no debe reconectar.
  const handlerRef = useRef(onEvent);
  useLayoutEffect(() => {
    handlerRef.current = onEvent;
  }, [onEvent]);

  useEffect(() => {
    if (!enabled) return;
    return subscribeSse("/api/v1/events", true, type, (raw) => {
      // Llega como {"type": …, "data": …}.
      const { data } = JSON.parse(raw) as { data: T | null };
      if (data) handlerRef.current(data);
    });
  }, [type, enabled]);
}
