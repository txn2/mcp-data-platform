import { useMemo } from "react";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { Hash, IdCard, Mail, Webhook, type LucideIcon } from "lucide-react";

import type { Channel, ChannelKind } from "@/api/admin/hooks/channels";
import { useResolvedRecipients, type Recipients, type RecipientsView } from "@/api/admin/hooks/settingSections";
import type { PickItem } from "@/lib/picker";
import { addressItem } from "@/lib/pickerPeople";
import { plural } from "@/lib/values";
import type { SectionField } from "./meet";

// Who one alert tells (#3503), as one list of choices: people by address,
// personas and channels, each with a mark of its own in front of its name.

export const NOBODY: Recipients = { people: [], personas: [], channels: [] };
const MOST = { people: 50, personas: 20, channels: 10 };
const PERSONA = "persona:";
const CHANNEL = "channel:";

export const isNobody = (r: Recipients) => r.people.length + r.personas.length + r.channels.length === 0;

/** A served list may be missing where nothing was ever chosen. */
export const recipientsOf = (r: Partial<Recipients> | null | undefined): Recipients => ({ people: r?.people ?? [], personas: r?.personas ?? [], channels: r?.channels ?? [] });

/** The order of the ids is the order they are shown in: personas, people, channels. */
export const toIds = (r: Recipients): string[] => [...r.personas.map((p) => PERSONA + p), ...r.people.map((p) => p.toLowerCase()), ...r.channels.map((c) => CHANNEL + c)];

export function fromIds(ids: string[]): Recipients {
  const cut = (start: string) => ids.filter((id) => id.startsWith(start)).map((id) => id.slice(start.length));
  return { personas: cut(PERSONA), channels: cut(CHANNEL), people: ids.filter((id) => !id.startsWith(PERSONA) && !id.startsWith(CHANNEL)) };
}

/** What is over its limit, or "". */
export function overMost(items: { id: string }[]): string {
  const { people, personas, channels } = fromIds(items.map((i) => i.id));
  if (people.length > MOST.people) return `Up to ${MOST.people} people. A persona tells more people at once.`;
  if (personas.length > MOST.personas) return `Up to ${MOST.personas} personas.`;
  return channels.length > MOST.channels ? `Up to ${MOST.channels} channels.` : "";
}

export const CHANNEL_KINDS: Record<ChannelKind, { name: string; icon: LucideIcon }> = {
  slack: { name: "Slack", icon: Hash },
  mattermost: { name: "Mattermost", icon: Hash },
  email: { name: "Email list", icon: Mail },
  webhook: { name: "Webhook", icon: Webhook },
};

export const channelItem = (c: Channel): PickItem => ({
  id: CHANNEL + c.name,
  name: c.name,
  detail: CHANNEL_KINDS[c.kind]?.name ?? c.kind,
  words: c.description,
  icon: CHANNEL_KINDS[c.kind]?.icon ?? Hash,
  group: "Channels",
  reason: c.enabled ? undefined : "Turned off",
});

const personaOf = (p: RecipientsView["persona_options"][number]): PickItem => ({
  id: PERSONA + p.name,
  name: p.display_name || p.name,
  words: p.name,
  detail: `Persona · ${plural(p.people, "person", "people")}`,
  icon: IdCard,
  group: "Personas",
});

/** Personas and channels to choose from. People are searched on the server. */
export const placesOf = (view: RecipientsView | undefined, channels: Channel[]): PickItem[] => [...(view?.persona_options ?? []).map(personaOf), ...channels.map(channelItem)];

export const outsider = (text: string) => addressItem(text, "Not in the portal");

type Trouble = Pick<PickItem, "trouble" | "minor">;

/** What is wrong with each that was chosen, to follow its name. */
function troublesOf(view: RecipientsView): Map<string, Trouble> {
  const all = (ids: string[], start: string, trouble: string, minor = false) => ids.map((id): [string, Trouble] => [start + id.toLowerCase(), { trouble, minor }]);
  return new Map([
    ...all(view.unknown_personas, PERSONA, "was deleted, so nobody is told through it. Remove it"),
    ...all(view.empty_personas, PERSONA, "has nobody in it yet, so nobody is told through it", true),
    ...all(view.unknown_channels, CHANNEL, "was deleted, so nothing reaches it. Remove it"),
    ...all(view.disabled_channels, CHANNEL, "is turned off, so nothing reaches it"),
    ...all(view.disconnected_channels, CHANNEL, "is disconnected, so nothing reaches it"),
    ...all(view.left, "", "has no access any more, and is not told anything"),
  ]);
}

/** The chosen ones as they are shown, also those that are not in the lists any more. */
export function chosenItems(r: Recipients, view: RecipientsView | undefined, places: PickItem[], names: Record<string, string>): PickItem[] {
  const troubles = view ? troublesOf(view) : new Map<string, Trouble>();
  const outside = new Set(view?.no_account.map((e) => e.toLowerCase()));
  return toIds(r).map((id) => {
    const known = places.find((p) => p.id === id);
    const trouble = troubles.get(id.toLowerCase());
    if (known) return { ...known, reason: undefined, ...trouble };
    if (id.startsWith(PERSONA)) return { id, name: id.slice(PERSONA.length), icon: IdCard, ...trouble };
    if (id.startsWith(CHANNEL)) return { id, name: id.slice(CHANNEL.length), icon: Hash, ...trouble };
    if (outside.has(id)) return { ...(outsider(id) ?? { id, name: id }), fresh: undefined };
    return { id, name: names[id] ?? id, email: id, detail: names[id] ? id : undefined, ...trouble };
  });
}

const FIRST = 4;

/** "Administrator, Priya Shah and 2 more", with the names that have been read so far. */
function sayRecipients(qc: QueryClient, options: RecipientsView["persona_options"], r: Recipients): string {
  if (isNobody(r)) return "nobody";
  const names = [
    ...r.personas.map((p) => options.find((o) => o.name === p)?.display_name || p),
    ...r.people.map((e) => qc.getQueryData<string>(["person-name", e.toLowerCase()]) || e),
    ...r.channels,
  ];
  const more = names.length - FIRST;
  return names.slice(0, FIRST).join(", ") + (more > 0 ? ` and ${more} more` : "");
}

/** The setting that every alert has. */
export function useRecipientsField<T extends { recipients: Recipients }>(): SectionField<T> {
  const qc = useQueryClient();
  const { data } = useResolvedRecipients(NOBODY);
  const options = data?.persona_options;
  return useMemo(() => ({ id: "recipients", label: "People, personas and channels", noUsual: true, say: ((r: Recipients) => sayRecipients(qc, options ?? [], r)) as SectionField<T>["say"] }), [qc, options]);
}
