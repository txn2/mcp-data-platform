import { useState } from "react";
import { IdCard, Mail } from "lucide-react";

import { useDirectoryUsers, type DirectoryQuery, type SharePersona } from "@/api/portal/hooks";
import type { DirectoryUser } from "@/api/portal/types";
import { parseEmailAddress } from "@/lib/emailAddress";
import { plural } from "@/lib/values";
import type { PickItem, PickSource } from "./picker";

/** Someone in the directory, by their address. */
export function personItem(u: DirectoryUser): PickItem {
  const name = [u.first_name, u.last_name].filter(Boolean).join(" ");
  const mark = [u.external && "External", !u.confirmed && "Invited"].filter(Boolean).join(", ");
  return { id: u.email.toLowerCase(), name: name || u.email, email: u.email, detail: name ? u.email : undefined, mark: mark || undefined, group: "People" };
}

/** A persona, by its name in the portal's settings. */
export function personaItem(p: SharePersona): PickItem {
  return {
    id: `persona:${p.name}`,
    name: p.display_name || p.name,
    words: p.name,
    detail: p.member_count === undefined ? "Persona" : `Persona · ${plural(p.member_count, "person", "people")}`,
    mark: p.external ? "External" : undefined,
    group: "Personas",
    icon: IdCard,
  };
}

/** An address the directory does not have, where one may be used. */
export function addressItem(text: string, detail: string): PickItem | null {
  const email = parseEmailAddress(text);
  return email ? { id: email, name: email, detail, icon: Mail, fresh: "New" } : null;
}

/** The people of the portal as a picker's source. The server searches them, and only once the list opens. */
export function usePeopleSource(more: Partial<PickSource> = {}, query: DirectoryQuery = {}): PickSource {
  const [text, setText] = useState<string | null>(null);
  const { data, isError, refetch } = useDirectoryUsers(text ?? "", text !== null, { limit: 50, ...query });
  return {
    word: ["person", "people"],
    placeholder: "Search by name or email",
    items: (data?.users ?? []).map(personItem),
    total: data?.total,
    loading: data === undefined && !isError,
    failed: isError,
    onRetry: () => { void refetch(); },
    onSearch: setText,
    ...more,
  };
}
