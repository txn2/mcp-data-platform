import type { SharePersona } from "@/api/portal/hooks";
import { Picker } from "@/components/ui/picker";
import { recipientFrom, useRecipientSource, type HasAccess, type Recipient, type RecipientCopy } from "./recipients";

export type { HasAccess, Recipient } from "./recipients";

const COPY = { guestDetail: "Invite as a guest", footer: "Someone without an account? Type their full email address to invite them." };

/**
 * RecipientSearch is the box people and personas are added from (#2291),
 * where the page lists what was picked itself. Someone who already has access
 * is listed with that, and cannot be picked.
 */
export function RecipientSearch({ personas, has, picked, onPick, placeholder = "Add people or personas", copy, blocked, disabled }: {
  personas: SharePersona[];
  has: HasAccess;
  /** Left out of the list. */
  picked: Set<string>;
  onPick: (r: Recipient) => void;
  placeholder?: string;
  /** What an address no one in the directory has is offered as, and the line under the results. */
  copy?: Partial<Omit<RecipientCopy, "placeholder">>;
  /** Why a recipient cannot be chosen here, undefined when it can (#2988). */
  blocked?: (r: Recipient) => string | undefined;
  /** Nothing can be typed or chosen, as while the last pick saves (#3000). */
  disabled?: boolean;
}) {
  const source = useRecipientSource(personas, { ...COPY, ...copy, placeholder }, { hides: picked, why: (key) => (has.has(key) ? "Has access" : undefined) });
  return (
    <Picker
      label={placeholder}
      source={source}
      value={[]}
      many
      disabled={disabled}
      refuse={(item) => blocked?.(recipientFrom(item, personas)) ?? ""}
      onChange={(_, items) => items.forEach((item) => onPick(recipientFrom(item, personas)))}
    />
  );
}
