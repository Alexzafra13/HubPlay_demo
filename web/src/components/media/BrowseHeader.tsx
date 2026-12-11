import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Search as SearchIcon, X } from "lucide-react";

// Título de la sección con una lupa a la derecha. La lupa abre aquí mismo
// una caja que busca dentro de la sección (no lleva a otra página); al
// cerrarla se borra la búsqueda.
export function BrowseHeader({
  title,
  query,
  placeholder,
  onQuery,
}: {
  title: string;
  query: string;
  placeholder: string;
  onQuery: (q: string) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(query !== "");
  // Texto propio: la URL se actualiza con retraso (transición del router) y,
  // si la caja leyera de ella, al escribir rápido se perdían letras.
  const [text, setText] = useState(query);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (open) inputRef.current?.focus();
  }, [open]);

  const change = (value: string) => {
    setText(value);
    onQuery(value);
  };

  const close = () => {
    change("");
    setOpen(false);
  };

  if (!open) {
    return (
      <div className="flex items-center gap-3">
        <h1 className="min-w-0 flex-1 truncate text-2xl font-semibold text-text-primary sm:text-3xl">
          {title}
        </h1>
        <button
          type="button"
          onClick={() => setOpen(true)}
          aria-label={placeholder}
          className="inline-flex size-10 shrink-0 cursor-pointer items-center justify-center rounded-full bg-white/[0.08] text-white/85 ring-1 ring-white/10 ring-inset transition-colors hover:bg-white/15 hover:text-white"
        >
          <SearchIcon className="size-5" strokeWidth={2} />
        </button>
      </div>
    );
  }

  return (
    <div className="flex items-center gap-2">
      <h1 className="sr-only">{title}</h1>
      <label className="flex h-10 min-w-0 flex-1 items-center gap-2 rounded-full bg-white/[0.08] px-3.5 ring-1 ring-white/10 ring-inset focus-within:ring-white/25">
        <SearchIcon className="size-4.5 shrink-0 text-white/55" strokeWidth={2} aria-hidden />
        <input
          ref={inputRef}
          type="search"
          value={text}
          onChange={(e) => change(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape") close();
          }}
          placeholder={placeholder}
          aria-label={placeholder}
          enterKeyHint="search"
          className="min-w-0 flex-1 bg-transparent text-base text-white placeholder:text-white/45 outline-none sm:text-sm [&::-webkit-search-cancel-button]:hidden"
        />
      </label>
      <button
        type="button"
        onClick={close}
        aria-label={t("browse.closeSearch")}
        className="inline-flex size-10 shrink-0 cursor-pointer items-center justify-center rounded-full text-white/70 transition-colors hover:bg-white/10 hover:text-white"
      >
        <X className="size-5" strokeWidth={2} />
      </button>
    </div>
  );
}
