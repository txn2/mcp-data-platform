import { Filter, UserRound } from "lucide-react";

import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import type { Action } from "@/components/ui/action-menu";
import type { ListState } from "@/lib/list";
import { toast } from "@/lib/toast";
import { sayCount } from "@/lib/values";
import type { NameOf } from "../list/columns";

const LEFT = "left";
const ONE = "owner_state";
export const ownersLeft = ({ filters }: ListState) => filters[ONE]?.length === 1 && filters[ONE][0] === LEFT;

/** All of them, or the ones that need a new owner. */
export function OwnerSwitch({ label, state, onState, all, counts = [] }: { label: string; state: ListState; onState: (state: ListState) => void; all?: number; counts?: { value: string; count?: number }[] }) {
  const n = all === undefined ? undefined : (counts.find((c) => c.value === LEFT)?.count ?? 0);
  const say = (word: string, count?: number) => (count === undefined ? word : `${word} ${sayCount(count)}`);
  return (
    <SegmentedControl
      className="max-md:w-full max-md:*:grow max-md:*:px-2"
      label={label}
      value={ownersLeft(state) ? LEFT : ""}
      onChange={(value) => onState({ ...state, page: 1, filters: { ...state.filters, [ONE]: value ? [value] : [] } })}
      options={[{ value: "", label: "All", text: say("All", all) }, { value: LEFT, label: "Owner has left", text: say("Owner has left", n) }]}
    />
  );
}

interface Owned {
  owner_email: string;
}

/** What only an administrator does from a list: give them to somebody else, and see all that one person has. */
export function ownerActions<T extends Owned>(many: string, { state, onState, nameOf, onOwner }: { state: ListState; onState: (state: ListState) => void; nameOf: NameOf; onOwner: (items: T[]) => void }) {
  return (items: T[]): Action[] => {
    const [first] = items;
    const owner: Action = { id: "owner", label: "Change the owner…", icon: UserRound, onSelect: () => onOwner(items) };
    if (items.length !== 1 || !first?.owner_email) return [owner];
    const name = nameOf(first.owner_email);
    return [owner, {
      id: "everything",
      label: `Everything of ${name}`,
      icon: Filter,
      onSelect: () => {
        onState({ ...state, q: "", page: 1, filters: { owner: [first.owner_email] } });
        toast({ text: `The list shows the ${many} of ${name}`, undo: () => onState(state) });
      },
    }];
  };
}
