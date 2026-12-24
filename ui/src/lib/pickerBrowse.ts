import * as React from "react";

import { finds, tidy, type PickItem } from "./picker";
import { useOffers } from "./pickerOffers";
import type { PickerState } from "./pickerState";

const PAGE = 50;

/** Every group, and only what is chosen, as values of the filter. */
export const ALL = "*";
export const CHOSEN = "@";

export type Browsing = ReturnType<typeof useBrowse>;

/** The whole list of a picker, with choices of its own until they are used. */
export function useBrowse(picker: PickerState, start: { text: string; chosen: boolean }) {
  const { source, many, value } = picker;
  const [text, setText] = React.useState(start.text);
  const [group, setGroup] = React.useState(start.chosen ? CHOSEN : ALL);
  const [limit, setLimit] = React.useState(PAGE);
  const [picked, setPicked] = React.useState(value);
  const [kept, setKept] = React.useState<PickItem[]>(picker.chosen);
  // What was chosen when the filter was set stays listed after it is unticked.
  const [pinned, setPinned] = React.useState(value);
  const offers = useOffers(source, text, true);
  const typed = tidy(text);

  const here = new Set(offers.items.map((i) => i.id));
  // What is chosen and not in the list any more stays in reach. One that the
  // server has further down is not in its place here, so only on request.
  const extra = kept.filter((k) => !here.has(k.id) && (!offers.server || group === CHOSEN));
  const inGroup = (i: PickItem) => {
    if (group === ALL) return true;
    return group === CHOSEN ? pinned.includes(i.id) : i.group === group;
  };
  const listed = [
    ...extra.filter((i) => inGroup(i) && finds(i, typed)),
    ...offers.items.filter((i) => inGroup(i) && (offers.server !== undefined || finds(i, typed))),
  ];
  const total = extra.length + offers.items.length;

  const flip = (item: PickItem, on: boolean) => {
    if (!kept.some((k) => k.id === item.id)) setKept([...kept, item]);
    if (!many) setPicked([item.id]);
    else setPicked(on ? [...picked, item.id] : picked.filter((id) => id !== item.id));
  };
  const show = (g: string) => {
    setGroup(g);
    setPinned(picked);
    setLimit(PAGE);
  };
  const over = picker.wrong(picked, kept);
  const dirty = picked.length !== value.length || picked.some((id) => !value.includes(id));
  return {
    text, group, picked, typed, offers, over, dirty, flip, show, total,
    shown: listed.slice(0, limit),
    count: listed.length,
    more: Math.min(PAGE, listed.length - limit),
    limit,
    groups: [...new Set(offers.items.map((i) => i.group ?? ""))].filter(Boolean),
    /** How many the server has when it sent only a part of them. */
    beyond: offers.server && group !== CHOSEN && offers.server.total > offers.items.length ? offers.server.total : 0,
    ready: dirty && !over && (many || picked.length > 0),
    chosen: () => kept.filter((k) => picked.includes(k.id)),
    search: (t: string) => { setText(t); setLimit(PAGE); },
    showMore: () => setLimit(limit + PAGE),
  };
}
