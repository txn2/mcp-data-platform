import { IdCard } from "lucide-react";

import { useAccessRoles, type AccessRole } from "@/api/admin/hooks/personaRoles";
import { firstOf } from "@/lib/peopleWords";
import { plural } from "@/lib/values";
import type { PickItem, PickSource } from "./picker";

const SHAPE = /^[\w.:-]{1,128}$/;
/** The platform keeps these for the personas it gives by hand. */
const KEPT = /^platform-persona:/i;

const people = (r: AccessRole) => (r.people > 0 ? `${plural(r.people, "person has", "people have")} it` : "Nobody has it now");

function roleItem(r: AccessRole, reason?: string): PickItem {
  const gives = r.gives.map((p) => p.display_name);
  return { id: r.role, name: r.role, detail: gives.length ? `${people(r)}, gives ${firstOf(gives)}` : people(r), group: gives.length ? "Gives a persona" : "Gives no persona", icon: IdCard, reason };
}

/** The roles of the platform as a picker's source. One it has never seen can be typed. */
export function useRoleSource({ reasonOf, ...more }: Partial<PickSource> & { /** Why a role cannot be chosen here. */ reasonOf?: (role: string) => string | undefined } = {}): PickSource {
  const { data, isError, refetch } = useAccessRoles();
  return {
    word: ["role", "roles"],
    placeholder: "Search roles, or type one",
    items: data && [...data].sort((a, b) => Number(b.gives.length > 0) - Number(a.gives.length > 0)).map((r) => roleItem(r, reasonOf?.(r.role))),
    loading: data === undefined && !isError,
    failed: isError,
    onRetry: () => { void refetch(); },
    accept: (text) => (SHAPE.test(text.trim()) && !KEPT.test(text.trim()) ? { id: text.trim(), name: text.trim(), detail: "Nobody has it now", icon: IdCard, fresh: "New" } : null),
    hint: "A role has letters, numbers and . _ - :",
    oneWord: true,
    ...more,
  };
}
