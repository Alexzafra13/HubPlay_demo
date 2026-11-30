import { useState } from "react";
import { useProviders, useUpdateProvider } from "@/api/hooks";
import { Badge, Skeleton } from "@/components/common";
import { Button } from "@/components/common/Button";
import { useTranslation } from 'react-i18next';
import { AdminPageHeader } from "./AdminPageHeader";
import { AdminCard } from "@/components/admin/AdminCard";
import { Eye, EyeOff } from "lucide-react";

const LANGUAGES = [
  { code: "es-ES", label: "Español" },
  { code: "en-US", label: "English" },
  { code: "fr-FR", label: "Français" },
  { code: "de-DE", label: "Deutsch" },
  { code: "it-IT", label: "Italiano" },
  { code: "pt-BR", label: "Português (Brasil)" },
  { code: "pt-PT", label: "Português" },
  { code: "ja-JP", label: "日本語" },
  { code: "ko-KR", label: "한국어" },
  { code: "zh-CN", label: "中文 (简体)" },
  { code: "ru-RU", label: "Русский" },
  { code: "nl-NL", label: "Nederlands" },
  { code: "pl-PL", label: "Polski" },
  { code: "sv-SE", label: "Svenska" },
  { code: "da-DK", label: "Dansk" },
  { code: "fi-FI", label: "Suomi" },
  { code: "nb-NO", label: "Norsk" },
  { code: "tr-TR", label: "Türkçe" },
  { code: "ar-SA", label: "العربية" },
  { code: "hi-IN", label: "हिन्दी" },
];

const PROVIDER_INFO: Record<string, { label: string; descriptionKey: string; keyPlaceholder: string; docsUrl: string; hasLanguage: boolean }> = {
  tmdb: {
    label: "TMDb",
    descriptionKey: "admin.providers.tmdbDescription",
    keyPlaceholder: "Enter your TMDb API key (v3 auth)",
    docsUrl: "https://www.themoviedb.org/settings/api",
    hasLanguage: true,
  },
  fanart: {
    label: "Fanart.tv",
    descriptionKey: "admin.providers.fanartDescription",
    keyPlaceholder: "Enter your Fanart.tv API key",
    docsUrl: "https://fanart.tv/get-an-api-key/",
    hasLanguage: false,
  },
  opensubtitles: {
    label: "OpenSubtitles",
    descriptionKey: "admin.providers.opensubsDescription",
    keyPlaceholder: "Enter your OpenSubtitles API key",
    docsUrl: "https://www.opensubtitles.com/en/consumers",
    hasLanguage: false,
  },
};

interface ProviderData {
  name: string;
  type: string;
  status: string;
  priority: number;
  has_api_key: boolean;
  config?: Record<string, string>;
}

function ProviderCard({ provider }: { provider: ProviderData }) {
  const { t } = useTranslation();
  const info = PROVIDER_INFO[provider.name] ?? {
    label: provider.name,
    descriptionKey: null,
    keyPlaceholder: "Enter API key",
    docsUrl: "",
    hasLanguage: false,
  };

  const [apiKey, setApiKey] = useState("");
  const [showKey, setShowKey] = useState(false);
  const [saved, setSaved] = useState(false);

  const currentLang = provider.config?.language ?? "en-US";

  const updateProvider = useUpdateProvider();

  const handleSaveKey = () => {
    if (!apiKey.trim()) return;
    updateProvider.mutate(
      { name: provider.name, data: { api_key: apiKey.trim() } },
      {
        onSuccess: () => {
          setSaved(true);
          setApiKey("");
          setTimeout(() => setSaved(false), 3000);
        },
      },
    );
  };

  const handleToggleStatus = () => {
    const newStatus = provider.status === "active" ? "disabled" : "active";
    updateProvider.mutate({ name: provider.name, data: { status: newStatus } });
  };

  const handleLanguageChange = (lang: string) => {
    updateProvider.mutate({
      name: provider.name,
      data: { config: { language: lang } },
    });
  };

  const isActive = provider.status === "active";

  const description = info.descriptionKey
    ? t(info.descriptionKey)
    : `${provider.type} provider`;

  return (
    <AdminCard
      title={info.label}
      description={description}
      aside={
        <button
          type="button"
          onClick={handleToggleStatus}
          disabled={updateProvider.isPending}
          aria-label={info.label}
          className={[
            "relative inline-flex h-6 w-11 shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-accent focus:ring-offset-2 focus:ring-offset-bg-base",
            isActive ? "bg-accent" : "bg-bg-elevated",
          ].join(" ")}
          role="switch"
          aria-checked={isActive}
        >
          <span
            className={[
              "pointer-events-none inline-block size-5 rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out",
              isActive ? "translate-x-5" : "translate-x-0",
            ].join(" ")}
          />
        </button>
      }
      footerHint={
        saved ? (
          <span className="text-success">{t('admin.providers.apiKeySaved')}</span>
        ) : updateProvider.isError ? (
          <span className="text-error">
            {t('admin.providers.saveFailed', { error: updateProvider.error?.message })}
          </span>
        ) : info.docsUrl ? (
          <a
            href={info.docsUrl}
            target="_blank"
            rel="noopener noreferrer"
            className="text-accent hover:underline"
          >
            {t('admin.providers.getApiKey')}
          </a>
        ) : null
      }
      footerActions={
        <Button
          size="sm"
          onClick={handleSaveKey}
          disabled={!apiKey.trim() || updateProvider.isPending}
        >
          {updateProvider.isPending ? t('common.saving') : t('common.save')}
        </Button>
      }
    >
      <div className="flex flex-col gap-4">
        <label className="flex flex-col gap-1.5">
          <span className="text-sm text-text-secondary">
            {t('admin.providers.apiKeyLabel', { defaultValue: 'Clave API' })}
            {provider.has_api_key && (
              <span className="ml-2 text-xs text-success">
                {t('admin.providers.apiKeySetShort', { defaultValue: 'configurada' })}
              </span>
            )}
          </span>
          <span className="relative block">
            <input
              type={showKey ? "text" : "password"}
              value={apiKey}
              onChange={(e) => setApiKey(e.target.value)}
              placeholder={
                provider.has_api_key
                  ? t('admin.providers.replaceKeyPlaceholder', {
                      defaultValue: '•••••••• (escribe otra para cambiarla)',
                    })
                  : info.keyPlaceholder
              }
              className="w-full rounded-[--radius-md] border border-border bg-bg-base px-3 py-2 pr-10 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none focus:ring-1 focus:ring-accent/30"
              onKeyDown={(e) => {
                if (e.key === "Enter") handleSaveKey();
              }}
            />
            <button
              type="button"
              onClick={() => setShowKey(!showKey)}
              className="absolute right-2 top-1/2 -translate-y-1/2 p-1 text-text-muted hover:text-text-primary"
              aria-label={showKey ? t('admin.providers.hideKey') : t('admin.providers.showKey')}
            >
              {showKey ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
            </button>
          </span>
        </label>

        {info.hasLanguage && (
          <label className="flex flex-col gap-1.5">
            <span className="text-sm text-text-secondary">
              {t('admin.providers.preferredLanguageLabel', { defaultValue: 'Idioma' })}
            </span>
            <select
              value={currentLang}
              onChange={(e) => handleLanguageChange(e.target.value)}
              className="w-full max-w-xs rounded-[--radius-md] border border-border bg-bg-base px-3 py-2 text-sm text-text-primary focus:border-accent focus:outline-none focus:ring-1 focus:ring-accent/30"
            >
              {LANGUAGES.map((lang) => (
                <option key={lang.code} value={lang.code}>
                  {lang.label}
                </option>
              ))}
            </select>
            <span className="text-xs text-text-muted">{t('admin.providers.languageHint')}</span>
          </label>
        )}
      </div>
    </AdminCard>
  );
}

export default function ProvidersAdmin() {
  const { t } = useTranslation();
  const { data: providers, isLoading, error } = useProviders();

  if (isLoading) {
    // Skeleton matches the per-provider card shape: title + description
    // line + an input row. Two cards because that's the typical default
    // population (TMDB + OpenSubtitles).
    return (
      <div className="flex flex-col gap-4">
        <Skeleton variant="text" width={200} height={20} />
        {Array.from({ length: 2 }, (_, i) => (
          <div
            key={`provider-skeleton-${i}`}
            className="rounded-[--radius-lg] border border-border bg-bg-card p-4"
          >
            <div className="mb-3 flex flex-col gap-2">
              <Skeleton variant="text" width="35%" height={16} />
              <Skeleton variant="text" width="70%" height={12} />
            </div>
            <Skeleton variant="rectangular" height={40} />
          </div>
        ))}
      </div>
    );
  }

  if (error) {
    return (
      <div className="flex flex-col items-center gap-3 py-16">
        <Badge variant="error">{t('admin.providers.error')}</Badge>
        <p className="text-sm text-text-muted">
          {t('common.loadErrorHint')}
        </p>
      </div>
    );
  }

  if (!providers || providers.length === 0) {
    return (
      <div className="flex flex-col gap-4">
        <AdminPageHeader section="metadata" flush />
        <p className="text-sm text-text-secondary">
          {t('admin.providers.noProviders')}
        </p>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-6">
      <AdminPageHeader section="metadata" flush />
      <p className="-mt-2 text-sm text-text-muted">
        {t('admin.providers.description')}
      </p>

      <div className="flex flex-col gap-4">
        {providers.map((provider) => (
          <ProviderCard key={provider.name} provider={provider} />
        ))}
      </div>
    </div>
  );
}
