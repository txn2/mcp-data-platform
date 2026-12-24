import { useState } from "react";
import { Mail } from "lucide-react";

import { useDirectoryUsers, type SharePersona } from "@/api/portal/hooks";
import type { SharePermission } from "@/api/portal/types";
import { finds, type PickItem, type PickSource } from "@/lib/picker";
import { addressItem, personaItem, usePeopleSource } from "@/lib/pickerPeople";

/** Someone a share can be addressed to: a person, a group, or an address with no account. */
export interface Recipient {
  key: string;
  kind: "person" | "group" | "guest";
  /** What the chip and the message after call them. */
  name: string;
  email?: string;
  persona?: string;
  count?: number;
}

/** What each recipient can already do, by key: "p:<address>" and "g:<persona>". */
export type HasAccess = Map<string, SharePermission>;

const PERSONA = "persona:";
const GUEST = "Guest";

/** keyOf is the key a picker's choice has in HasAccess. */
export const keyOf = (id: string): string => (id.startsWith(PERSONA) ? `g:${id.slice(PERSONA.length)}` : `p:${id}`);

/** idOf is the picker's name for a recipient, the other way about. */
export const idOf = (key: string): string => (key.startsWith("g:") ? PERSONA : "") + key.slice(2);

/** itemFrom is a recipient as the picker shows them. */
export function itemFrom(r: Recipient, personas: SharePersona[]): PickItem {
  const persona = personas.find((p) => p.name === r.persona);
  if (persona) return personaItem(persona);
  return { id: idOf(r.key), name: r.name, email: r.email, ...(r.kind === "guest" && { icon: Mail, fresh: GUEST }) };
}

/** recipientFrom reads a picker's choice as who a share is made to. */
export function recipientFrom(item: PickItem, personas: SharePersona[]): Recipient {
  const key = keyOf(item.id);
  if (item.id.startsWith(PERSONA)) {
    const persona = item.id.slice(PERSONA.length);
    return { key, kind: "group", name: item.name, persona, count: personas.find((p) => p.name === persona)?.member_count };
  }
  return { key, kind: item.fresh ? "guest" : "person", name: item.name, email: item.email ?? item.name };
}

export interface RecipientCopy {
  placeholder: string;
  /** What an address no one in the directory has is offered as. */
  guestDetail: string;
  /** The line under the list. */
  footer: string;
}

/**
 * useRecipientSource is the personas and the people of the portal as one
 * list, with a whole address no one there has offered as a guest. `why` says
 * why one cannot be chosen; `hides` leaves one out.
 */
export function useRecipientSource(personas: SharePersona[], copy: RecipientCopy, { why, hides }: { why?: (key: string) => string | undefined; hides?: Set<string> } = {}): PickSource {
  const [text, setText] = useState("");
  const people = usePeopleSource();
  const shown = (i: PickItem) => !hides?.has(keyOf(i.id));
  const groups = personas.map(personaItem).filter((i) => shown(i) && finds(i, text));
  const found = (people.items ?? []).filter(shown);
  return {
    ...people,
    word: ["person or persona", "people and personas"],
    placeholder: copy.placeholder,
    hint: copy.footer,
    items: [...groups, ...found].map((i) => ({ ...i, reason: why?.(keyOf(i.id)) })),
    total: Math.max(people.total ?? 0, found.length) + groups.length,
    onSearch: (typed) => {
      setText(typed);
      people.onSearch?.(typed);
    },
    accept: (typed) => {
      const made = addressItem(typed, copy.guestDetail);
      if (!made) return null;
      const id = made.id.toLowerCase();
      return shown({ ...made, id }) ? { ...made, id, email: made.name, fresh: GUEST, reason: why?.(keyOf(id)) } : null;
    },
  };
}

/** useNamesFound is the addresses whose person fits a text, for a list that holds addresses alone. */
export function useNamesFound(text: string): Set<string> {
  const { data } = useDirectoryUsers(text, text !== "", { limit: 50 });
  return new Set(text === "" ? [] : (data?.users ?? []).map((u) => u.email.toLowerCase()));
}
