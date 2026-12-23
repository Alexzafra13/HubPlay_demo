// Admin information architecture — single source of truth for the
// sidebar (AdminLayout) and every page header (AdminPageHeader).
//
// Grouped by what the admin is trying to do, not by backend package:
//   Panel     → how is the server doing right now
//   Contenido → what's in the catalogue and where it comes from
//   Personas  → who can use it (local users, paired servers)
//   Servidor  → how it runs (one short page per concern instead of the
//               old single "Sistema" page that stacked ~15 blocks)

import type { ComponentType } from "react";
import {
  Activity,
  Database,
  FileText,
  Gauge,
  Globe,
  Library,
  Network,
  PlayCircle,
  Puzzle,
  ShieldCheck,
  Tags,
  Tv,
  Users,
} from "lucide-react";
import type { User } from "@/api/types";
import type { Permission } from "@/hooks/useCan";

export type AdminSectionId =
  | "home"
  | "libraries"
  | "metadata"
  | "sources"
  | "hubtv"
  | "users"
  | "servers"
  | "status"
  | "playback"
  | "network"
  | "database"
  | "security"
  | "logs";

export interface AdminSection {
  id: AdminSectionId;
  to: string;
  icon: ComponentType<{ className?: string }>;
  /** i18n key + Spanish fallback for the nav label / page title. */
  labelKey: string;
  label: string;
  /** One sentence under the page title. Keep it short. */
  descriptionKey: string;
  description: string;
  /** Basta con uno. Sin esto la ve cualquier admin. Son los mismos permisos
   *  que exige el servidor: si no, la página solo enseñaría errores 403. */
  needs?: Permission[];
}

export interface AdminNavGroup {
  id: string;
  labelKey: string;
  label: string;
  items: AdminSection[];
}

export const ADMIN_NAV: AdminNavGroup[] = [
  {
    id: "panel",
    labelKey: "admin.nav.groups.panel",
    label: "Panel",
    items: [
      {
        id: "home",
        to: "/admin/dashboard",
        icon: Gauge,
        labelKey: "admin.nav.home",
        label: "Inicio",
        descriptionKey: "admin.nav.homeDesc",
        description: "Qué está pasando ahora en tu servidor.",
      },
    ],
  },
  {
    id: "content",
    labelKey: "admin.nav.groups.content",
    label: "Contenido",
    items: [
      {
        id: "libraries",
        to: "/admin/libraries",
        icon: Library,
        labelKey: "admin.nav.libraries",
        label: "Bibliotecas",
        descriptionKey: "admin.nav.librariesDesc",
        description: "Carpetas de películas y series, y listas de TV en directo.",
        needs: ["can_manage_libraries", "can_manage_iptv"],
      },
      {
        id: "metadata",
        to: "/admin/providers",
        icon: Tags,
        labelKey: "admin.nav.metadata",
        label: "Metadatos",
        descriptionKey: "admin.nav.metadataDesc",
        description: "De dónde salen carátulas, sinopsis y subtítulos.",
        needs: ["can_manage_libraries"],
      },
      {
        id: "sources",
        to: "/admin/sources",
        icon: Puzzle,
        labelKey: "admin.nav.sources",
        label: "Fuentes",
        descriptionKey: "admin.nav.sourcesDesc",
        description: "Add-ons de streaming: pega la URL de su manifest.json.",
        needs: ["is_owner"],
      },
      {
        id: "hubtv",
        to: "/admin/hubtv",
        icon: Tv,
        labelKey: "admin.nav.hubtv",
        label: "HubPlay TV",
        descriptionKey: "admin.nav.hubtvDesc",
        description: "Canales de TV hechos con tu biblioteca, que ve todo el mundo en TV en vivo.",
        needs: ["is_owner"],
      },
    ],
  },
  {
    id: "people",
    labelKey: "admin.nav.groups.people",
    label: "Personas",
    items: [
      {
        id: "users",
        to: "/admin/users",
        icon: Users,
        labelKey: "admin.nav.users",
        label: "Usuarios",
        descriptionKey: "admin.nav.usersDesc",
        description: "Quién entra, qué puede ver y qué puede administrar.",
        needs: ["can_manage_users"],
      },
      {
        id: "servers",
        to: "/admin/federation",
        icon: Network,
        labelKey: "admin.nav.servers",
        label: "Servidores amigos",
        descriptionKey: "admin.nav.serversDesc",
        description: "Comparte bibliotecas con otros HubPlay.",
        needs: ["is_owner"],
      },
    ],
  },
  {
    id: "server",
    labelKey: "admin.nav.groups.server",
    label: "Servidor",
    items: [
      {
        id: "status",
        to: "/admin/system",
        icon: Activity,
        labelKey: "admin.nav.status",
        label: "Estado",
        descriptionKey: "admin.nav.statusDesc",
        description: "CPU, memoria, disco y salud de los componentes.",
      },
      {
        id: "playback",
        to: "/admin/system/playback",
        icon: PlayCircle,
        labelKey: "admin.nav.playback",
        label: "Reproducción",
        descriptionKey: "admin.nav.playbackDesc",
        description: "Transcodificación, aceleración por hardware y límites.",
        needs: ["is_owner"],
      },
      {
        id: "network",
        to: "/admin/system/network",
        icon: Globe,
        labelKey: "admin.nav.network",
        label: "Red y acceso",
        descriptionKey: "admin.nav.networkDesc",
        description: "Cómo se llega al servidor desde fuera.",
        needs: ["is_owner"],
      },
      {
        id: "database",
        to: "/admin/system/database",
        icon: Database,
        labelKey: "admin.nav.database",
        label: "Base de datos",
        descriptionKey: "admin.nav.databaseDesc",
        description: "Copias de seguridad y motor de base de datos.",
        needs: ["is_owner"],
      },
      {
        id: "security",
        to: "/admin/system/security",
        icon: ShieldCheck,
        labelKey: "admin.nav.security",
        label: "Seguridad",
        descriptionKey: "admin.nav.securityDesc",
        description: "Claves de sesión y registro de acciones sensibles.",
        needs: ["can_view_audit"],
      },
      {
        id: "logs",
        to: "/admin/system/logs",
        icon: FileText,
        labelKey: "admin.nav.logs",
        label: "Registros",
        descriptionKey: "admin.nav.logsDesc",
        description: "Lo que el servidor va escribiendo, en directo.",
      },
    ],
  },
];

export function findAdminSection(id: AdminSectionId): AdminSection {
  for (const g of ADMIN_NAV) {
    for (const it of g.items) if (it.id === id) return it;
  }
  throw new Error(`unknown admin section ${id}`);
}

/** Hasta saber quién es la cuenta no se esconde nada: el servidor decide. */
export function canOpenSection(section: AdminSection, me: User | undefined): boolean {
  return !me || !section.needs || section.needs.some((p) => me[p]);
}

export function visibleAdminNav(me: User | undefined): AdminNavGroup[] {
  return ADMIN_NAV.map((g) => ({ ...g, items: g.items.filter((it) => canOpenSection(it, me)) })).filter(
    (g) => g.items.length > 0,
  );
}
