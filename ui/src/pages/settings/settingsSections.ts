// The sections of Admin > Settings (#2093), in nav order. Each is a route
// beneath SETTINGS_ROUTE; /admin/settings itself opens the first. A new
// section is one entry here and its card in AdminSettingsPage's SECTION_CARDS.

export const SETTINGS_ROUTE = "/admin/settings";

export const SECTION_GROUPS = ["Delivery", "Alerts", "Content", "Endpoints", "Deployment", "Access"] as const;

export const SETTINGS_SECTIONS = [
  { id: "email", label: "Email", group: "Delivery" },
  { id: "channels", label: "Channels", group: "Delivery" },
  { id: "general-feedback", label: "General feedback", group: "Delivery" },
  { id: "platform-feedback", label: "Platform feedback", group: "Delivery" },
  // Alerts in name order (#2909): each says who it tells with one control.
  { id: "api-changes", label: "API changes", group: "Alerts" },
  { id: "application-databases", label: "Application databases", group: "Alerts" },
  { id: "approvals-queue", label: "Approvals", group: "Alerts" },
  { id: "connection-revocations", label: "Connection revocations", group: "Alerts" },
  { id: "knowledge-review", label: "Knowledge review", group: "Alerts" },
  { id: "run-failures", label: "Run failures", group: "Alerts" },
  { id: "storage", label: "Storage", group: "Alerts" },
  { id: "webhooks", label: "Webhooks", group: "Alerts" },
  { id: "maps", label: "Maps", group: "Content" },
  { id: "sites", label: "Sites", group: "Content" },
  { id: "embed-hosts", label: "Embed hosts", group: "Content" },
  { id: "attributes", label: "Attributes", group: "Content" },
  { id: "resources", label: "Resources", group: "Content" },
  { id: "bot-checks", label: "Bot checks", group: "Endpoints" },
  { id: "integrations", label: "Integrations", group: "Deployment" },
  { id: "references", label: "References", group: "Deployment" },
  { id: "file-scanner", label: "File scanner", group: "Deployment" },
  { id: "refused-addresses", label: "Refused addresses", group: "Deployment" },
  { id: "personas", label: "Personas", group: "Access" },
  { id: "access-requests", label: "Access requests", group: "Access" },
  { id: "draft-limits", label: "Draft limits", group: "Access" },
] as const satisfies readonly { id: string; label: string; group: (typeof SECTION_GROUPS)[number] }[];

export type SettingsSectionId = (typeof SETTINGS_SECTIONS)[number]["id"];

// SETTINGS_LINKS are entries the nav lists among the sections that open
// another page: the Dashboard's Delivery history, beside Channels (#2906).
export const SETTINGS_LINKS: readonly { label: string; after: SettingsSectionId; path: string }[] = [
  { label: "Delivery history", after: "channels", path: "/admin/audit#delivery" },
];

// isSettingsSection reports whether id names a section.
export function isSettingsSection(id: string): id is SettingsSectionId {
  return SETTINGS_SECTIONS.some((s) => s.id === id);
}

// settingsSectionFor is the section a route names: the first for
// /admin/settings itself and for a path naming no section.
export function settingsSectionFor(route: string): SettingsSectionId {
  const id = route.slice(SETTINGS_ROUTE.length + 1);
  return isSettingsSection(id) ? id : SETTINGS_SECTIONS[0].id;
}

// settingsSectionPath is a section's route.
export function settingsSectionPath(id: SettingsSectionId): string {
  return `${SETTINGS_ROUTE}/${id}`;
}
