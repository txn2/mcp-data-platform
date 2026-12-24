import type { PickItem } from "@/lib/picker";
import { addressItem, usePeopleSource } from "@/lib/pickerPeople";
import { Picker } from "@/components/ui/picker";

interface Props {
  /** The person's email address, or "". */
  value: string;
  onChange: (email: string) => void;
  placeholder?: string;
  /** Names the box, for a label beside it. */
  id?: string;
  invalid?: boolean;
}

const accept = (text: string): PickItem | null => addressItem(text, "Not in the portal yet");

/**
 * One person, by their address (#614). It searches the people of the portal,
 * and takes the address of someone who is not in it yet. "Name <address>", as a
 * mail program copies it, becomes the address. When the list cannot be loaded a
 * whole address still works.
 */
export function UserPicker({ value, onChange, placeholder = "Name or email", id, invalid }: Props) {
  const source = usePeopleSource({ accept, placeholder });
  return (
    <Picker
      id={id}
      label="Person"
      invalid={invalid}
      source={source}
      value={value ? [value.toLowerCase()] : []}
      known={value && !source.items?.some((i) => i.id === value.toLowerCase()) ? [{ id: value.toLowerCase(), name: value, email: value }] : undefined}
      onChange={(ids) => onChange(ids[0] ?? "")}
    />
  );
}
