import { useState } from "react";
import { IdCard, Mail } from "lucide-react";

import { useDirectoryUsers, type DirectoryQuery, type SharePersona } from "@/api/portal/hooks";
import type { DirectoryUser } from "@/api/portal/types";
import { parseEmailAddress } from "@/lib/emailAddress";
import { isUnconfirmed, sayPerson } from "@/lib/person";
import { plural } from "@/lib/values";
import { finds, type PickItem, type PickSource } from "./picker";

/** Someone in the directory, by their address. */
export function personItem(u: DirectoryUser): PickItem {
  const name = [u.first_name, u.last_name].filter(Boolean).join(" ");
  const mark = [u.external && "External", !u.confirmed && "Invited"].filter(Boolean).join(", ");
  return { id: u.email.toLowerCase(), name: sayPerson(name, u.email), email: u.email, detail: name && !isUnconfirmed(u.email) ? u.email : undefined, mark: mark || undefined, group: "People" };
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

/** What a list holds besides people, such as personas, before or after them. */
interface Others {
  before?: PickItem[];
  after?: PickItem[];
}

const peopleIn = (found: { users: DirectoryUser[] } | undefined): PickItem[] => (found?.users ?? []).map(personItem);

/** The people of the portal as a picker's source. The server searches them, and only once the list opens. The others are searched here. */
export function usePeopleSource(more: Partial<PickSource> = {}, query: DirectoryQuery = {}, { before = [], after = [] }: Others = {}): PickSource {
  const [text, setText] = useState<string | null>(null);
  const fits = (i: PickItem) => finds(i, text ?? "");
  const [first, last] = [before.filter(fits), after.filter(fits)];
  const { data, isError, refetch } = useDirectoryUsers(text ?? "", text !== null, { limit: 50, ...query });
  return {
    word: ["person", "people"],
    placeholder: "Search by name or email",
    items: [...first, ...peopleIn(data), ...last],
    total: data && data.total + first.length + last.length,
    loading: data === undefined && !isError,
    failed: isError,
    onRetry: () => { void refetch(); },
    onSearch: setText,
    ...more,
  };
}
