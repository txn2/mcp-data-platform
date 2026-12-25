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
      "connection-revocations": "Connection revocations",
      "knowledge-review": "Knowledge review",
      "run-failures": "Run failures",
      storage: "Storage",
      webhooks: "Webhooks",
    },
  },
  { title: "Content", sections: { maps: "Maps", sites: "Sites", "embed-hosts": "Embed hosts", attributes: "Attributes", resources: "Resources" } },
  { title: "Endpoints", sections: { "bot-checks": "Bot checks" } },
  { title: "Deployment", sections: { integrations: "Integrations", references: "References", "file-scanner": "File scanner", "refused-addresses": "Refused addresses" } },
  { title: "Access", sections: { personas: "Personas", "access-requests": "Access requests", "draft-limits": "Draft limits" } },
] as const;

type KeysOf<T> = T extends unknown ? keyof T : never;
export type SectionId = KeysOf<(typeof SECTION_GROUPS)[number]["sections"]>;

const IDS = SECTION_GROUPS.flatMap((g) => Object.keys(g.sections)) as SectionId[];

export const isSection = (id: string): id is SectionId => IDS.some((s) => s === id);

/** What an address under Settings ends in: a section, "" for Settings itself, or something that is no section. */
export const endOf = (route: string): string => route.split(/[?#]/)[0]!.slice(SETTINGS_ROUTE.length + 1).replace(/\/+$/, "");

export const sectionPath = (id: string): string => `${SETTINGS_ROUTE}/${id}`;
