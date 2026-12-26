import * as React from "react";

import { afterPress } from "./afterPress";
import { useOffers, type Offers } from "./pickerOffers";
import { useEscapeFirst } from "./pickerEscape";
import { useLatest } from "./useLatest";
import {
  listed,
  overLimit,
  putBack,
  sayPasted,
  splitPasted,
  tidy,
  type Missed,
  type Offer,
  type PickItem,
  type PickSource,
  type Section,
} from "./picker";
import { wasPutThere } from "./pickerArrival";
import { onlyMeaning, takeSeveral } from "./pickerPaste";

export interface PickerOptions {
  /** The field's name: read out, and the title of the list on a phone. */
  label: string;
  source: PickSource;
  value: string[];
  onChange: (ids: string[], items: PickItem[]) => void;
  /** Several can be chosen. */
  many?: boolean;
  /** Chosen ones the list may not hold: changed since, or not yet loaded. */
  known?: PickItem[];
  max?: number;
  /** A limit of another kind: what is wrong with these, or "". */
  limit?: (items: PickItem[]) => string;
  /** Why one cannot be chosen here, or "". */
  refuse?: (item: PickItem) => string;
}

interface Said {
  text: string;
  undo?: () => void;
}

/** The parts of a picker the cursor can be put on. */
export type Spot = "main" | "missed" | { chip: string };

const spotSelector = (spot: Spot) => (typeof spot === "string" ? `[data-pick="${spot}"]` : `[data-pick-chip="${CSS.escape(spot.chip)}"]`);

/** Puts the cursor somewhere in the picker once it is drawn. */
function useCursor(box: React.RefObject<HTMLElement | null>) {
  const next = React.useRef<Spot | null>(null);
  React.useLayoutEffect(() => {
    if (!next.current) return;
    // What a paste left out stands beside the box.
    const around = box.current?.parentElement;
    const el = around?.querySelector<HTMLElement>(spotSelector(next.current)) ?? around?.querySelector<HTMLElement>(spotSelector("main"));
    next.current = null;
    el?.focus();
  });
  /** Once a window over the page has closed and given the cursor away. */
  const back = () => setTimeout(() => box.current?.querySelector<HTMLElement>(spotSelector("main"))?.focus());
  return { go: (spot: Spot) => { next.current = spot; }, back };
}

/** What is chosen, as items: from the page, the list, or what was picked here before. */
function useChosen({ value, known = [], source }: PickerOptions, offers: Offers) {
  const [kept, setKept] = React.useState<PickItem[]>([]);
  const all = [...known, ...kept, ...offers.items, ...(source.items ?? [])];
  const byId = (id: string): PickItem => all.find((i) => i.id === id) ?? { id, name: id };
  const keep = (items: PickItem[]) => setKept((was) => [...items, ...was.filter((i) => !items.some((n) => n.id === i.id))]);
  return { chosen: value.map(byId), byId, keep };
}

const strip = ({ adds: _, ...item }: Offer): PickItem => item;

export type PickerState = ReturnType<typeof usePicker>;

/**
 * Everything a picker does, without how it looks. Typed text is never lost: it
 * is chosen when it is exactly a name or a value the source accepts, and
 * otherwise stays in the box with what is wrong with it.
 */
export function usePicker(options: PickerOptions) {
  const { source, value, many = false, max, label } = options;
  const live = useLatest(options);
  const box = React.useRef<HTMLDivElement>(null);
  const [open, setOpen] = React.useState(false);
  const [text, setText] = React.useState("");
  const [at, setAt] = React.useState(-1);
  const [stuck, setStuck] = React.useState(false);
  const [refusal, setRefusal] = React.useState("");
  const [missed, setMissed] = React.useState<{ title: string; list: Missed[] } | null>(null);
  const [said, setSaid] = React.useState<Said | null>(null);
  const [browsing, setBrowsing] = React.useState<{ text: string; chosen: boolean } | null>(null);
  const [goes, setGoes] = React.useState(false);
  const cursor = useCursor(box);
  const offers = useOffers(source, text, open);
  const { chosen, byId, keep } = useChosen(options, offers);

  const items = offers.items.map((i) => {
    const why = i.reason ?? options.refuse?.(i);
    return why ? { ...i, reason: why } : i;
  });
  // Whether what is typed is new is only known once the list has answered.
  const offering = offers.loading ? { ...source, accept: undefined, create: undefined } : source;
  const sections: Section[] = open ? listed(offering, items, text, offers.server) : [];
  const lines = sections.flatMap((s) => s.offers);

  const wrong = (ids: string[], extra: PickItem[] = []) => {
    const over = overLimit(ids.length, max, source.word);
    return over || live.current.limit?.(ids.map((id) => extra.find((i) => i.id === id) ?? byId(id))) || "";
  };
  const put = (ids: string[], extra: PickItem[] = []) => {
    if (extra.length) keep(extra);
    setRefusal("");
    live.current.onChange(ids, ids.map((id) => extra.find((i) => i.id === id) ?? byId(id)));
  };

  const start = (first = -1) => {
    setSaid(null);
    setRefusal("");
    setStuck(false);
    setAt(text ? 0 : first);
    setOpen(true);
  };
  /** Closes the list. What is still typed stays, and is said to be unchosen. */
  const shut = (left = text) => {
    setOpen(false);
    setAt(-1);
    setGoes(false);
    setText(left);
    setStuck(tidy(left) !== "");
  };
  const type = (typed: string) => {
    if (!open) start();
    setRefusal("");
    setText(typed);
    setAt(tidy(typed) ? 0 : -1);
  };

  const removeAll = (ids: string[], words: string) => {
    const before = live.current.value;
    put(before.filter((id) => !ids.includes(id)));
    setSaid({
      text: words,
      undo: () => {
        const now = live.current.value;
        put(live.current.many ? putBack(now, before, ids) : before);
        setSaid(null);
        cursor.go("main");
      },
    });
  };
  const remove = (id: string, stay = false) => {
    const next = value[value.indexOf(id) + 1] ?? value[value.indexOf(id) - 1];
    removeAll([id], `Removed ${byId(id).name}`);
    cursor.go(stay || !next || !many ? "main" : { chip: next });
  };

  const add = (offer: Offer) => {
    const item = strip(offer);
    const ids = many ? [...value, item.id] : [item.id];
    const over = wrong(ids, [item]);
    if (over) {
      setRefusal(over);
      return;
    }
    put(ids, [item]);
    setSaid({ text: `${item.name} selected` });
    cursor.go("main");
    if (many) {
      setText("");
      setAt(-1);
    } else shut("");
  };
  /** A press on a chosen one takes it out. Enter only ever adds. */
  const choose = (offer: Offer, byKey = false) => {
    if (value.includes(offer.id)) {
      if (!many) {
        shut("");
        cursor.go("main");
      } else if (byKey) {
        setText("");
        setAt(-1);
        setSaid({ text: `${offer.name} is already selected` });
      } else remove(offer.id, true);
      return;
    }
    if (!offer.reason) add(offer);
  };

  const several = async (raw: string, rest = "") => {
    const parts = splitPasted(raw, source, items);
    if (!many) {
      type(parts[0] ?? "");
      setRefusal(`Only one can be selected here. Not selected: ${parts.slice(1).join(", ").slice(0, 120)}.`);
      return;
    }
    setText(rest);
    const got = await takeSeveral(parts, { source, items, value: live.current.value, refuse: live.current.refuse, wrong });
    if (got.fresh.length) put(got.ids, got.fresh);
    const title = sayPasted(got.fresh.length, got.had, got.missed.length);
    if (!got.missed.length) return setSaid({ text: title });
    setMissed({ title, list: got.missed });
    shut(rest);
    cursor.go("missed");
  };

  /** Takes the one thing that was typed, and says so: the cursor may be elsewhere already. */
  const take = (item: PickItem) => {
    const before = value;
    const ids = many ? [...value, item.id] : [item.id];
    const over = wrong(ids, [item]);
    if (over) {
      setRefusal(over);
      return shut();
    }
    put(ids, [item]);
    shut("");
    const undo = () => {
      const now = live.current.value;
      put(many ? now.filter((id) => id !== item.id) : before);
      setSaid(null);
      cursor.go("main");
    };
    setSaid({ text: `${label}: ${many ? "added" : "now"} ${item.name}`, undo });
  };
  /** On leaving: takes what is typed when it can only mean one thing, and keeps it when not. */
  const settle = () => {
    const typed = tidy(text);
    if (typed && many && !offers.loading && /[,;]/.test(typed)) {
      setOpen(false);
      return void several(text);
    }
    const only = typed ? onlyMeaning(source, offers.loading ? [] : items, typed) : null;
    if (only && !value.includes(only.id)) take(only);
    else shut(only ? "" : text);
  };

  const enter = () => {
    const line = lines[at];
    // The one that is marked can be chosen while more are on the way.
    if (offers.loading && !line) return setGoes(text !== "");
    if (/[,;]/.test(tidy(text))) return void several(text);
    if (line) choose(line, true);
  };
  const enterNow = useLatest(enter);
  React.useEffect(() => {
    if (!goes || offers.loading) return;
    setGoes(false);
    enterNow.current();
  }, [goes, offers.loading, enterNow]);

  const move = (by: 1 | -1) => {
    if (!open) return start(0);
    const n = lines.length;
    if (n) setAt(at < 0 ? (by === 1 ? 0 : n - 1) : (at + by + n) % n);
  };

  const byKey = (e: React.KeyboardEvent<HTMLInputElement>) => {
    const last = value[value.length - 1];
    const keys: Record<string, () => void> = {
      ArrowDown: () => move(1),
      ArrowUp: () => move(-1),
      Enter: () => (open ? enter() : start()),
    };
    if (many && last !== undefined && !e.currentTarget.value) keys["Backspace"] = () => remove(last, true);
    const does = keys[e.key];
    if (!does || e.nativeEvent.isComposing) return;
    e.preventDefault();
    does();
  };

  useEscapeFirst(open, () => {
    shut();
    cursor.go("main");
  });

  const settleNow = useLatest(() => { if (open) settle(); });
  const leave = (e: React.FocusEvent<HTMLElement>) => {
    // Another window or tab took the cursor: it comes back to where it was.
    if (e.currentTarget.contains(e.relatedTarget) || !document.hasFocus()) return;
    afterPress(() => settleNow.current());
  };
  const arrive = () => { if (!open && !wasPutThere()) start(); };

  const unselected = stuck
    ? `“${tidy(text).slice(0, 60)}” is not in the list${!many && chosen[0] ? `. The selection is still ${chosen[0].name}` : ""}. Select an item from the list or clear the field.`
    : "";

  return {
    label, source, many, max, value, chosen, box, open, text, at, sections, items, offers, missed, said, browsing,
    /** What keeps the form from being sent, or "". */
    problem: unselected || wrong(value),
    refusal,
    start, type, move, byKey, choose, remove, arrive, leave,
    close: () => { settle(); cursor.go("main"); },
    clear: () => { shut(""); cursor.go("main"); },
    paste: (e: React.ClipboardEvent) => {
      const raw = e.clipboardData.getData("text");
      const parts = splitPasted(raw, source, items);
      if (parts.length < 2) return;
      e.preventDefault();
      void several(raw);
    },
    removeAll: () => { removeAll(value, `Removed all ${value.length}`); cursor.go("main"); },
    retry: () => { offers.retry(); cursor.go("main"); },
    lookFor: (m: Missed) => { dropMissed(m); setText(tidy(m.text)); setAt(0); setStuck(false); setOpen(true); cursor.go("main"); },
    useGuess: (m: Missed) => { dropMissed(m); if (m.guess && !value.includes(m.guess.id)) add(m.guess); setOpen(false); },
    dropMissed: () => { setMissed(null); cursor.go("main"); },
    browse: (onlyChosen = false) => {
      const typed = tidy(text);
      shut("");
      cursor.go("main");
      setBrowsing({ text: onlyChosen ? "" : typed, chosen: onlyChosen });
    },
    browsed: (ids: string[] | null, picked: PickItem[] = []) => {
      setBrowsing(null);
      if (ids) put(ids, picked);
      cursor.back();
    },
    wrong,
    refuse: options.refuse,
    toMain: () => cursor.go("main"),
  };

  function dropMissed(m: Missed) {
    setMissed((was) => {
      const list = was?.list.filter((x) => x !== m) ?? [];
      return list.length ? { title: `${list.length} ${list.length === 1 ? "was" : "were"} not added`, list } : null;
    });
  }
}
