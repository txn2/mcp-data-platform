import { StateEffect, StateField, type EditorState, type Extension, type Range } from "@codemirror/state";
import { Decoration, EditorView, type DecorationSet } from "@codemirror/view";

import { placesIn } from "./documentFind";

// Finding words in an editor. The search bar is the page's own, so only what
// is found and where the reader is lives here.

/** More places than this are not counted. */
export const MOST_FOUND = 5000;

interface Place {
  from: number;
  to: number;
}

export interface Search {
  words: string;
  places: Place[];
  at: number;
}

const NONE: Search = { words: "", places: [], at: 0 };
const setWords = StateEffect.define<string>();
const setAt = StateEffect.define<number>();
/** Goes to the first place from here on. */
const setFrom = StateEffect.define<number>();

const placesFrom = (state: EditorState, words: string) => placesIn(state.doc.toString(), words).slice(0, MOST_FOUND);

const nextFrom = (places: Place[], position: number) => Math.max(0, places.findIndex((p) => p.from >= position));

export const searchField = StateField.define<Search>({
  create: () => NONE,
  update(search, tr) {
    let next = search;
    if (tr.docChanged && search.words) {
      const places = placesFrom(tr.state, search.words);
      const here = search.places[search.at];
      next = { ...search, places, at: here ? nextFrom(places, tr.changes.mapPos(here.from, 1)) : 0 };
    }
    for (const effect of tr.effects) {
      if (effect.is(setWords)) next = effect.value ? { words: effect.value, places: placesFrom(tr.state, effect.value), at: 0 } : NONE;
      if (effect.is(setAt)) next = { ...next, at: effect.value };
      if (effect.is(setFrom)) next = { ...next, at: nextFrom(next.places, effect.value) };
    }
    return next;
  },
});

const found = Decoration.mark({ class: "cm-found" });
const foundHere = Decoration.mark({ class: "cm-found cm-found-here" });

/** Only the places in view are drawn: thousands of them would slow typing. */
function marks(view: EditorView): DecorationSet {
  const { places, at } = view.state.field(searchField);
  const { from, to } = view.viewport;
  const out: Range<Decoration>[] = [];
  places.forEach((p, i) => {
    if (p.to >= from && p.from <= to) out.push((i === at ? foundHere : found).range(p.from, p.to));
  });
  return Decoration.set(out);
}

export function searching(onSearch: (search: Search) => void): Extension {
  return [
    searchField,
    EditorView.decorations.of(marks),
    EditorView.updateListener.of((u) => {
      const now = u.state.field(searchField);
      if (now !== u.startState.field(searchField)) onSearch(now);
    }),
  ];
}

const reveal = (view: EditorView) => {
  const { places, at } = view.state.field(searchField);
  const here = places[at];
  if (here) view.dispatch({ effects: EditorView.scrollIntoView(here.from, { y: "center" }) });
};

export function lookFor(view: EditorView, words: string) {
  view.dispatch({ effects: setWords.of(words) });
  reveal(view);
}

export function stepSearch(view: EditorView, by: 1 | -1) {
  const { places, at } = view.state.field(searchField);
  if (places.length === 0) return;
  view.dispatch({ effects: setAt.of((at + by + places.length) % places.length) });
  reveal(view);
}

/** Ends the search. The place the reader was at stays selected. */
export function endSearch(view: EditorView) {
  const { places, at } = view.state.field(searchField);
  const here = places[at];
  view.dispatch({ effects: setWords.of(""), ...(here ? { selection: { anchor: here.from, head: here.to } } : {}) });
}

export function replaceHere(view: EditorView, text: string) {
  const { places, at } = view.state.field(searchField);
  const here = places[at];
  if (!here) return;
  view.dispatch({ changes: { ...here, insert: text }, effects: setFrom.of(here.from + text.length), userEvent: "input.replace" });
  reveal(view);
}

/** Replaces every place, also those past the count, and says how many. */
export function replaceEvery(view: EditorView, text: string): number {
  const { words } = view.state.field(searchField);
  const places = placesIn(view.state.doc.toString(), words);
  view.dispatch({ changes: places.map((p) => ({ ...p, insert: text })), userEvent: "input.replace.all" });
  return places.length;
}
