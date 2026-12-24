import { useTranslation } from "react-i18next";

/** Escribe minutos como "8 h 24 min". */
export function useWatchTime(): (minutes: number) => string {
  const { t } = useTranslation();
  return (total) => {
    const hours = Math.floor(total / 60);
    const minutes = total % 60;
    if (hours === 0) return t("admin.summary.minutesShort", { minutes });
    if (minutes === 0) return t("admin.summary.hoursShort", { hours });
    return t("admin.summary.hoursMinutesShort", { hours, minutes });
  };
}
