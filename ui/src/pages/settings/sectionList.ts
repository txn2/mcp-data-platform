// The sections of Settings, in the order of the list (#3502). What each one
// shows is in SettingsPage, and the words that find it in searchWords.

export const SETTINGS_ROUTE = "/admin/settings";

export const SECTION_GROUPS = [
  { title: "Delivery", sections: { email: "Email", channels: "Channels", "general-feedback": "General feedback", "platform-feedback": "Platform feedback" } },
  {
    title: "Alerts and limits",
    sections: {
      "api-changes": "API changes",
      "application-databases": "Application databases",
      "approvals-queue": "Approvals",
      "connection-revocations": "Connection sign-in",
      "knowledge-review": "Knowledge review",
      "run-failures": "Failed runs",
      storage: "Storage",
      webhooks: "Webhooks",
    },
  },
  { title: "Content", sections: { maps: "Maps", sites: "Sites", "embed-hosts": "Embedded content", attributes: "Attributes", logs: "Logbooks", resources: "Resources" } },
  { title: "Platform", sections: { "bot-checks": "Bot protection", integrations: "Integrations", references: "Link format", "file-scanner": "Virus scanner", "refused-addresses": "Blocked addresses" } },
  { title: "Access", sections: { personas: "Personas", "access-requests": "Access requests", "draft-limits": "Draft limits" } },
] as const;

type KeysOf<T> = T extends unknown ? keyof T : never;
export type SectionId = KeysOf<(typeof SECTION_GROUPS)[number]["sections"]>;

const IDS = SECTION_GROUPS.flatMap((g) => Object.keys(g.sections)) as SectionId[];

export const isSection = (id: string): id is SectionId => IDS.some((s) => s === id);

/** What an address under Settings ends in: a section, "" for Settings itself, or something that is no section. */
export const endOf = (route: string): string => route.split(/[?#]/)[0]!.slice(SETTINGS_ROUTE.length + 1).replace(/\/+$/, "");

export const sectionPath = (id: string): string => `${SETTINGS_ROUTE}/${id}`;

/** One setting of a section: the section opens, and the cursor goes to it (#3640). */
export const settingPath = (section: SectionId, setting: string): string => `${sectionPath(section)}#${encodeURIComponent(setting)}`;
