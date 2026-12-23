import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useListSize } from "@/hooks/useListSize";
import {
  Maximize2,
  Minimize2,
  Pause,
  Play,
  Search,
  Trash2,
  X,
} from "lucide-react";
import { Button } from "@/components/common";
import { ConnectionPill, LevelToggle, LogRow } from "./LogRow";
import { type LogEntry, ALL_LEVELS, type Level, moduleOf } from "./logEntry";

// Registros en directo (SSE). Al conectar, el servidor manda las últimas
// entradas y luego cada nueva; al reconectar sigue desde el último id que
// recibió el navegador, así que no hay que descartar repetidas aquí.

const MAX_ENTRIES = 800;

export function LogsPanel() {
  const { t } = useTranslation();
  const [entries, setEntries] = useState<LogEntry[]>([]);
  const [paused, setPaused] = useState(false);
  const [connected, setConnected] = useState(false);
  const [search, setSearch] = useState("");
  // Niveles activos: por defecto INFO/WARN/ERROR. DEBUG fuera para
  // que un servidor con DEBUG abierto no inunde la vista; el admin
  // lo activa cuando quiere mirar bajo el capó.
  const [activeLevels, setActiveLevels] = useState<Set<Level>>(
    () => new Set<Level>(["INFO", "WARN", "ERROR"]),
  );
  // Filter por modulo: vacio = todos. Se rellena al click en un chip
  // de cualquier entrada.
  const [moduleFilter, setModuleFilter] = useState<string | null>(null);
  const [fullscreen, setFullscreen] = useState(false);

  // Buffered new entries while paused so the operator catches up
  // when they un-pause instead of missing whatever happened during.
  const bufferRef = useRef<LogEntry[]>([]);
  const [bufferedCount, setBufferedCount] = useState(0);
  const scrollRef = useRef<HTMLDivElement>(null);
  const pausedRef = useRef(paused);
  // Al final de la lista: las líneas nuevas arrastran. Se apunta al hacer
  // scroll; medido al llegar una línea, su propia altura ya cuenta como
  // haber subido.
  const followRef = useRef(true);
  // Dónde lo dejó el propio panel: el aviso de ese scroll llega después,
  // con más líneas ya puestas, y parecería que se ha subido a leer.
  const autoTopRef = useRef(0);

  useEffect(() => {
    pausedRef.current = paused;
  }, [paused]);

  // SSE wiring. Recreated only on mount/unmount; pause is handled
  // in the consumer rather than by tearing down the connection.
  useEffect(() => {
    const es = new EventSource("/api/v1/admin/system/logs/stream", {
      withCredentials: true,
    });
    es.onopen = () => setConnected(true);
    es.onerror = () => setConnected(false);
    es.onmessage = (ev) => {
      try {
        const e = JSON.parse(ev.data as string) as LogEntry;
        if (pausedRef.current) {
          bufferRef.current.push(e);
          if (bufferRef.current.length > MAX_ENTRIES) {
            bufferRef.current = bufferRef.current.slice(-MAX_ENTRIES);
          }
          setBufferedCount(bufferRef.current.length);
        } else {
          setEntries((prev) => {
            const next = prev.concat(e);
            return next.length > MAX_ENTRIES ? next.slice(-MAX_ENTRIES) : next;
          });
        }
      } catch {
        // Malformed payload — skip rather than tear down the stream.
      }
    };
    return () => es.close();
  }, []);

  const onTogglePause = () => {
    if (paused) {
      const drained = bufferRef.current;
      bufferRef.current = [];
      setBufferedCount(0);
      setEntries((prev) => prev.concat(drained).slice(-MAX_ENTRIES));
    }
    setPaused(!paused);
  };

  // Filtrado memoizado: levels + module + search en cascada.
  const visible = useMemo(() => {
    const q = search.trim().toLowerCase();
    return entries.filter((e) => {
      if (!activeLevels.has(e.level as Level)) return false;
      const mod = moduleOf(e);
      if (moduleFilter && mod !== moduleFilter) return false;
      if (q.length > 0) {
        const hay =
          `${e.level} ${mod} ${e.msg} ${JSON.stringify(e.attrs ?? {})}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [entries, activeLevels, moduleFilter, search]);

  // Modulos vistos en el buffer actual — chips arriba para click-
  // filter sin tener que escribir el nombre.
  const knownModules = useMemo(() => {
    const set = new Set<string>();
    for (const e of entries) {
      const m = moduleOf(e);
      if (m) set.add(m);
    }
    return Array.from(set).sort();
  }, [entries]);

  // Layout y no efecto normal: que no se pinte un instante arriba.
  useLayoutEffect(() => {
    const el = scrollRef.current;
    if (paused || !el || !followRef.current) return;
    el.scrollTop = el.scrollHeight;
    autoTopRef.current = el.scrollTop;
  }, [visible, paused]);

  const toggleLevel = (lvl: Level) => {
    setActiveLevels((prev) => {
      const next = new Set(prev);
      if (next.has(lvl)) {
        next.delete(lvl);
      } else {
        next.add(lvl);
      }
      return next;
    });
  };

  // Only the newest N matching lines stay on screen (100 on phones,
  // 300 on desktop); older ones are one click away. The buffer itself
  // still keeps MAX_ENTRIES for search and filters.
  const baseLimit = useListSize("lines");
  const [extraOlder, setExtraOlder] = useState(0);
  const limit = baseLimit + extraOlder;
  const shown = visible.length > limit ? visible.slice(-limit) : visible;
  const hiddenOlder = visible.length - shown.length;

  const containerCls = fullscreen
    ? "fixed inset-4 z-50 flex flex-col gap-3 rounded-(--radius-lg) border border-border bg-bg-card p-5 shadow-2xl"
    : "flex flex-col gap-3 rounded-(--radius-lg) border border-border bg-bg-card p-5";

  return (
    <div className={containerCls}>
      {/* Controls. The page header already says what this is. */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <ConnectionPill connected={connected} t={t} />
          <Button
            size="sm"
            variant="ghost"
            onClick={onTogglePause}
            title={
              paused
                ? t("admin.logs.resume", { defaultValue: "Reanudar" })
                : t("admin.logs.pause", { defaultValue: "Pausar" })
            }
          >
            {paused ? (
              <Play className="size-3.5" />
            ) : (
              <Pause className="size-3.5" />
            )}
          </Button>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => setEntries([])}
            title={t("admin.logs.clear", {
              defaultValue: "Limpiar pantalla",
            })}
          >
            <Trash2 className="size-3.5" />
          </Button>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => setFullscreen((f) => !f)}
            title={
              fullscreen
                ? t("admin.logs.exitFullscreen", {
                    defaultValue: "Salir de pantalla completa",
                  })
                : t("admin.logs.fullscreen", {
                    defaultValue: "Pantalla completa",
                  })
            }
          >
            {fullscreen ? (
              <Minimize2 className="size-3.5" />
            ) : (
              <Maximize2 className="size-3.5" />
            )}
          </Button>
        </div>
      </div>

      {/* Toolbar: search + level toggles */}
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative flex-1 min-w-[200px]">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-text-muted" />
          <input
            type="text"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder={t("admin.logs.searchPlaceholder", {
              defaultValue: "Buscar en mensaje, módulo, atributos…",
            })}
            className="w-full rounded-md border border-border bg-bg-elevated pl-8 pr-8 py-1.5 text-xs text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
          {search && (
            <button
              type="button"
              onClick={() => setSearch("")}
              aria-label={t("admin.logs.clearSearch", {
                defaultValue: "Limpiar búsqueda",
              })}
              className="absolute right-2 top-1/2 -translate-y-1/2 text-text-muted hover:text-text-primary"
            >
              <X className="size-3" />
            </button>
          )}
        </div>
        <div className="flex items-center gap-1 rounded-md border border-border bg-bg-elevated p-0.5">
          {ALL_LEVELS.map((lvl) => (
            <LevelToggle
              key={lvl}
              level={lvl}
              active={activeLevels.has(lvl)}
              onClick={() => toggleLevel(lvl)}
            />
          ))}
        </div>
      </div>

      {/* Module chips — solo se muestran si hay modules en el buffer
          actual. Click activa el filtro; el chip activo lleva una X
          para limpiarlo. */}
      {knownModules.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-[10px] uppercase tracking-wider text-text-muted">
            {t("admin.logs.modulesLabel", { defaultValue: "Módulos" })}
          </span>
          {knownModules.map((m) => {
            const active = moduleFilter === m;
            return (
              <button
                key={m}
                type="button"
                onClick={() => setModuleFilter(active ? null : m)}
                className={[
                  "inline-flex items-center gap-1 rounded-full px-2 py-0.5 font-mono text-[10px] transition-colors",
                  active
                    ? "bg-accent/15 text-accent ring-1 ring-accent/30"
                    : "bg-bg-elevated text-text-secondary hover:bg-bg-hover hover:text-text-primary",
                ].join(" ")}
              >
                {m}
                {active && <X className="size-2.5" />}
              </button>
            );
          })}
        </div>
      )}

      {/* Log box */}
      <div
        ref={scrollRef}
        onScroll={(e) => {
          const el = e.currentTarget;
          if (el.scrollTop === autoTopRef.current) return;
          followRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 32;
        }}
        className={[
          "overflow-y-auto rounded-md border border-border-subtle bg-bg-base",
          fullscreen ? "flex-1" : "h-80",
        ].join(" ")}
      >
        {visible.length === 0 ? (
          <p className="px-4 py-8 text-center text-xs text-text-muted">
            {entries.length === 0
              ? t("admin.logs.empty", {
                  defaultValue:
                    "No hay entradas todavía. Se mostrarán aquí en cuanto el servidor escriba algo.",
                })
              : t("admin.logs.emptyFiltered", {
                  defaultValue: "Ningún log coincide con los filtros actuales.",
                })}
          </p>
        ) : (
          <ul className="flex flex-col divide-y divide-border-subtle/40">
            {hiddenOlder > 0 && (
              <li className="px-3 py-2 text-center">
                <button
                  type="button"
                  onClick={() => setExtraOlder((n) => n + baseLimit)}
                  className="text-xs text-accent hover:underline"
                >
                  {t("admin.logs.showOlder", {
                    defaultValue: "Ver {{count}} anteriores",
                    count: Math.min(baseLimit, hiddenOlder),
                  })}
                </button>
              </li>
            )}
            {shown.map((e) => (
              <LogRow key={e.seq} entry={e} />
            ))}
          </ul>
        )}
      </div>

      {/* Footer hints */}
      <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-text-muted">
        <span>
          {t("admin.logs.counter", {
            defaultValue: "{{v}} / {{n}} entradas",
            v: shown.length,
            n: entries.length,
          })}
        </span>
        {paused && bufferedCount > 0 && (
          <span>
            {t("admin.logs.pausedHint", {
              defaultValue:
                "Pausado · {{n}} entrada(s) en cola, se aplicarán al reanudar.",
              n: bufferedCount,
            })}
          </span>
        )}
      </div>
    </div>
  );
}

