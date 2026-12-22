// LibraryEditModal — edits an existing library in a side sheet.
//
// Shape: target-driven, no separate isOpen flag. When the parent
// has a Library to edit it passes it in; null closes.
//
// Lives in a Sheet, not a Modal, because editing a row is a
// contextual action — the user wants to keep the row list visible
// while they tweak. The folder picker is still a step inside the
// SAME sheet (view: 'form' | 'browse') so a leaked overlay remains
// structurally impossible.

import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Button, Input, Sheet } from "@/components/common";
import { FolderBrowserContent } from "@/components/setup/FolderBrowser";
import { useRefreshM3U, useUpdateLibrary, usePrefetchBrowseLibraryDirectories } from "@/api/hooks";
import type { IPTVSource, IPTVSourceType, Library } from "@/api/types";
import { SOURCE_OPTIONS } from "./constants";
import { LanguageMultiSelect } from "./LanguageMultiSelect";
import { EMPTY_SOURCE_FIELDS, resolveSource } from "./liveTvFormState";
import { PreflightButton } from "./PreflightButton";
import { EpgField, SourceFields, SourceTabs } from "./SourceFields";
import { TLSInsecureToggle } from "./TLSInsecureToggle";

/** La contraseña no se recibe: si viene una escrita, cuenta como cambio. */
function sourceChanged(lib: Library, { password, ...source }: IPTVSource): boolean {
  return (
    !!password ||
    (Object.keys(source) as (keyof typeof source)[]).some((k) => (source[k] ?? "") !== (lib[k] ?? ""))
  );
}

interface LibraryEditModalProps {
  target: Library | null;
  onClose: () => void;
}

export function LibraryEditModal({ target, onClose }: LibraryEditModalProps) {
  const { t } = useTranslation();
  const updateLibrary = useUpdateLibrary();
  const refreshM3U = useRefreshM3U();

  const [name, setName] = useState("");
  const [path, setPath] = useState("");
  const [sourceType, setSourceType] = useState<IPTVSourceType>("m3u");
  const [fields, setFields] = useState(EMPTY_SOURCE_FIELDS);
  const [epgURL, setEPGURL] = useState("");
  const [languageFilter, setLanguageFilter] = useState<string[]>([]);
  const [tlsInsecure, setTLSInsecure] = useState(false);
  const [view, setView] = useState<"form" | "browse">("form");

  // Hydrate from target on each open. `target` is the source of
  // truth; local state mirrors it while the modal is shown.
  //
  // The lint rule (set-state-in-effect) is too aggressive for the
  // sync-controlled-local-state-from-prop pattern: the alternative
  // is keying the whole subtree by target.id and lifting the form
  // into its own component, which would force a Sheet remount on
  // every edit and lose the open-animation. Trade-off documented.
  /* eslint-disable react-hooks/set-state-in-effect */
  useEffect(() => {
    if (!target) {
      setView("form");
      return;
    }
    setName(target.name);
    setPath((target.paths ?? [])[0] ?? "");
    setSourceType(target.source_type ?? "m3u");
    setFields({
      ...EMPTY_SOURCE_FIELDS,
      m3uURL: target.m3u_url ?? "",
      baseURL: target.base_url ?? "",
      username: target.username ?? "",
      xtreamFormat: target.xtream_format ?? "api",
      tunerURL: target.tuner_url ?? "",
      userAgent: target.user_agent ?? "",
    });
    setEPGURL(target.epg_url ?? "");
    setLanguageFilter(target.language_filter ?? []);
    setTLSInsecure(target.tls_insecure ?? false);
  }, [target]);
  /* eslint-enable react-hooks/set-state-in-effect */

  const prefetchBrowse = usePrefetchBrowseLibraryDirectories();
  useEffect(() => {
    if (!target) return;
    void prefetchBrowse();
  }, [target, prefetchBrowse]);

  // Lo ya guardado (contraseña, archivo) vale si no se cambia de tipo.
  const saved = target?.source_type ?? "m3u";
  const source = resolveSource(sourceType, fields, t, saved);

  function submit() {
    if (!target || !name.trim()) return;

    if (target.content_type === "livetv") {
      if (!source.ok) return;
      updateLibrary.mutate(
        {
          id: target.id,
          data: {
            name: name.trim(),
            ...source.source,
            epg_url: epgURL.trim(),
            language_filter: languageFilter,
            tls_insecure: tlsInsecure,
          },
          playlist: source.playlist,
        },
        {
          onSuccess: () => {
            // Con otra fuente los canales de antes ya no valen.
            if (source.playlist || sourceChanged(target, source.source)) refreshM3U.mutate(target.id);
            onClose();
          },
        },
      );
      return;
    }

    if (!path.trim()) return;
    updateLibrary.mutate(
      {
        id: target.id,
        data: { name: name.trim(), paths: [path.trim()] },
      },
      { onSuccess: onClose },
    );
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault();
    submit();
  }

  return (
    <Sheet
      isOpen={target !== null}
      onClose={onClose}
      title={
        view === "browse"
          ? t("admin.libraries.browseFolders")
          : t("admin.libraries.editLibrary")
      }
      description={
        view === "form" && target
          ? `${target.content_type} · ${target.id.slice(0, 8)}`
          : undefined
      }
      size="lg"
      footer={
        view === "form" ? (
          <>
            <Button variant="secondary" onClick={onClose}>
              {t("common.cancel")}
            </Button>
            <Button
              isLoading={updateLibrary.isPending}
              onClick={submit}
            >
              {t("common.save")}
            </Button>
          </>
        ) : null
      }
    >
      {view === "browse" ? (
        <FolderBrowserContent
          useAdmin
          onSelect={(picked) => {
            setPath(picked);
            setView("form");
          }}
          onCancel={() => setView("form")}
        />
      ) : (
        <form onSubmit={handleSubmit} className="flex flex-col gap-5">
          <Input
            label={t("admin.libraries.name")}
            placeholder={t("admin.libraries.namePlaceholder")}
            value={name}
            onChange={(e) => setName(e.target.value)}
            required
          />

          {target?.content_type === "livetv" ? (
            <>
              <SourceTabs value={sourceType} options={SOURCE_OPTIONS} onChange={setSourceType} />
              <SourceFields
                type={sourceType}
                value={fields}
                onChange={(p) => setFields((prev) => ({ ...prev, ...p }))}
                onTypeChange={setSourceType}
                saved={saved}
              />
              <EpgField type={sourceType} value={epgURL} onChange={setEPGURL} />

              <LanguageMultiSelect
                value={languageFilter}
                onChange={setLanguageFilter}
              />

              <TLSInsecureToggle
                value={tlsInsecure}
                onChange={setTLSInsecure}
              />

              {sourceType !== "m3u_file" && (
                <PreflightButton
                  source={source.ok ? source.source : null}
                  tlsInsecure={tlsInsecure}
                  libraryId={target.id}
                />
              )}
            </>
          ) : (
            <div className="flex flex-col gap-2">
              <div className="flex items-end gap-2">
                <div className="flex-1">
                  <Input
                    label={t("admin.libraries.path")}
                    placeholder={t("admin.libraries.pathPlaceholder")}
                    value={path}
                    onChange={(e) => setPath(e.target.value)}
                    required
                  />
                </div>
                <Button
                  type="button"
                  variant="secondary"
                  onClick={() => setView("browse")}
                >
                  {t("common.browse")}
                </Button>
              </div>
            </div>
          )}

          {updateLibrary.error && (
            <p className="text-xs text-error">{updateLibrary.error.message}</p>
          )}

          {/* Hidden submit button so Enter still submits the form. The
              visible action lives in the sheet footer. */}
          <button type="submit" className="hidden" aria-hidden tabIndex={-1} />
        </form>
      )}
    </Sheet>
  );
}
