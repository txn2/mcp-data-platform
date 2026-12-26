import { plural } from "@/lib/values";

// What in the portal calls an operation: an automation, an endpoint or a prompt.

export type UserKind = "script" | "endpoint" | "prompt";
export interface User {
  kind: UserKind;
  id: string;
  name: string;
}

export const USER_WORDS: Record<UserKind, string> = { script: "automation", endpoint: "endpoint", prompt: "prompt" };

const PAGES: Record<UserKind, (id: string) => string> = {
  script: (id) => `/admin/automations/${encodeURIComponent(id)}`,
  endpoint: (id) => `/admin/automations/endpoints/${encodeURIComponent(id)}`,
  prompt: (id) => `/admin/prompts/${encodeURIComponent(id)}`,
};
export const userPage = ({ kind, id }: User) => PAGES[kind](id);

const FEW = 3;

/** "the automation “Weekly returns” and the prompt “Late orders”", each once. */
export function sayUsers(users: User[], begins = false): string {
  const names = [...new Set(users.map((u) => `the ${USER_WORDS[u.kind]} “${u.name.slice(0, 80)}”`))];
  const said = names.length > FEW
    ? `${names.slice(0, 2).join(", ")} and ${plural(names.length - 2, "other")}`
    : [names.slice(0, -1).join(", "), names[names.length - 1]].filter(Boolean).join(" and ");
  return begins ? said.charAt(0).toUpperCase() + said.slice(1) : said;
}
