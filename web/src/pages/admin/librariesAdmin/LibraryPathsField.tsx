import { useTranslation } from "react-i18next";
import { Plus, X } from "lucide-react";
import { Button, Input } from "@/components/common";

/** Las carpetas de una biblioteca; al menos una. */
export function LibraryPathsField({
  paths,
  onChange,
  onBrowse,
}: {
  paths: string[];
  onChange: (paths: string[]) => void;
  onBrowse: (index: number) => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="flex flex-col gap-2">
      {paths.map((path, i) => (
        // Sin id propio: la posición es la identidad de la fila.
        <div key={i} className="flex items-end gap-2">
          <div className="min-w-0 flex-1">
            <Input
              label={i === 0 ? t("admin.libraries.path") : undefined}
              aria-label={i === 0 ? undefined : `${t("admin.libraries.path")} ${i + 1}`}
              placeholder={t("admin.libraries.pathPlaceholder")}
              value={path}
              onChange={(e) => onChange(paths.map((p, j) => (j === i ? e.target.value : p)))}
              required
            />
          </div>
          <Button type="button" variant="secondary" onClick={() => onBrowse(i)}>
            {t("common.browse")}
          </Button>
          {paths.length > 1 && (
            <Button
              type="button"
              variant="ghost"
              aria-label={`${t("common.remove")} ${path}`}
              onClick={() => onChange(paths.filter((_, j) => j !== i))}
            >
              <X className="size-4" />
            </Button>
          )}
        </div>
      ))}
      <Button
        type="button"
        variant="ghost"
        size="sm"
        className="self-start"
        onClick={() => onChange([...paths, ""])}
      >
        <Plus className="size-4" />
        {t("admin.libraries.addFolder")}
      </Button>
    </div>
  );
}
