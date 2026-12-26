import { http, HttpResponse } from "msw";

import type { Account } from "@/api/portal/hooks/account";
import type { PortalAccess } from "@/lib/portalAccess";
import { mockAgo, mockPersonaOf } from "../data/access";
import { mockHeldNow, mockPersonOf, MOCK_ME } from "../data/accessPeople";

// The signed-in person's own account (#2883, #3434).

const SECTIONS: [keyof PortalAccess, string][] = [
  ["apis", "APIs"], ["assets", "Assets"], ["automations", "Automations"], ["catalog", "Catalog"], ["feedback", "Feedback"], ["knowledge", "Knowledge"],
  ["memory", "Memory"], ["prompts", "Prompts"], ["resources", "Resources"], ["scratch_tables", "Scratch tables"], ["search", "Search"], ["sites", "Sites"],
];

const analyst = () => globalThis.localStorage?.getItem("mock-persona") === "analyst";
const shown = (name: string, ...sources: Account["source"][]): Account["personas"][number] => {
  const p = mockPersonaOf(name)!;
  const sections = SECTIONS.filter(([key]) => p.portal[key] && p.portal[key] !== "none").map(([key, label]) => ({ key, name: label }));
  return { name, display_name: p.display_name, description: p.description || undefined, sections, sources };
};

const SECOND = { address: "s.chen@example.org", added_by: "lisa.chang@example.com", added_at: mockAgo(210) };

function account(): Account {
  const p = mockPersonOf(MOCK_ME)!;
  const personas = analyst()
    ? [shown("data-engineer", "identity_provider"), shown("seasonal-staff", "assigned")]
    : mockHeldNow(p).map((h) => shown(h.name, h.by_hand ? "assigned" : "identity_provider"));
  return {
    email: p.email, primary_email: p.main ?? p.email, personas, source: "identity_provider", signed_in_with: "account",
    addresses: [...p.others.map(({ address, added_by, added_at }) => ({ address, added_by, added_at })), SECOND], notify_to: p.messages_to ?? "",
  };
}

export const peopleHandlers = [
  http.get("/api/v1/portal/me/account", () => HttpResponse.json(account())),

  http.put("/api/v1/portal/me/notify-to", async ({ request }) => {
    const p = mockPersonOf(MOCK_ME)!;
    const address = ((await request.json()) as { address: string }).address;
    p.messages_to = address === (p.main ?? p.email) ? undefined : address;
    return HttpResponse.json(account());
  }),
];
