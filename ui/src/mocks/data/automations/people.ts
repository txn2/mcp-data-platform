import type { Grant, Principal } from "@/api/automations/access";
import { ago, ME, SAM, type MockAutomation } from "./store";

// Who can be given an automation, and who has it.

const day = 1440;
const persona = (principal: string, display_name: string, people: number): Principal => ({ principal_kind: "persona", principal, display_name, people });
const role = (principal: string, people: number): Principal => ({ principal_kind: "role", principal, people });
const key = (principal: string, days?: number, more: Partial<Principal> = {}): Principal => ({ principal_kind: "api_key", principal, ...(days !== undefined && { last_used_at: ago(days * day + 40) }), ...more });

export const PRINCIPALS: Principal[] = [
  persona("store-managers", "Store managers", 212),
  persona("analyst", "Analyst", 31),
  persona("finance", "Finance", 9),
  persona("season-staff", "Season staff", 0),
  key("supplier-sync", 0),
  key("warehouse-tablets", 3),
  key("website"),
  key("reporting-app", 1, { note: "The configuration file has a key with this name too. Access goes to the key made in the portal." }),
  role("data-analysts", 31),
  role("store-managers", 212),
  role("night-shift", 0),
  ...Array.from({ length: 60 }, (_, i) => key(`store-${100 + i}-till`, 0)),
];

const given = new Map<string, Grant[]>();
const by = (p: Principal, granted_by: string, days: number): Grant => ({ ...p, granted_by, created_at: ago(days * day) });

function first(a: MockAutomation): Grant[] {
  if (a.id === "script-001") return [by(PRINCIPALS[0]!, ME, 31), by(PRINCIPALS[4]!, ME, 18), by({ principal_kind: "deleted_key", principal: "old-till" }, SAM, 200), by({ principal_kind: "role", principal: "regional-leads", missing: true }, ME, 120)];
  if (a.id === "au-longest") return PRINCIPALS.slice(0, 60).map((p, i) => by(p, i % 3 ? a.owner : SAM, i + 1));
  return a.id === "au-hours" ? [by(PRINCIPALS[3]!, ME, 2)] : [];
}

export function grantsOf(a: MockAutomation): Grant[] {
  if (!given.has(a.id)) given.set(a.id, first(a));
  return given.get(a.id)!;
}
export const setGrants = (a: MockAutomation, list: Grant[]) => given.set(a.id, list);
