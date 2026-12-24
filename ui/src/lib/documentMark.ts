import { RangeSet, StateEffect, StateField, type Extension } from "@codemirror/state";
import { EditorView, gutterLineClass, GutterMarker } from "@codemirror/view";

class Bad extends GutterMarker {
  elementClass = "cm-mistake";
}

const bad = new Bad();
const setLine = StateEffect.define<number | null>();

const field = StateField.define<RangeSet<GutterMarker>>({
  create: () => RangeSet.empty,
  update(marks, tr) {
    let next = marks.map(tr.changes);
    for (const effect of tr.effects) {
      if (!effect.is(setLine)) continue;
      const line = effect.value;
      next = line && line <= tr.state.doc.lines ? RangeSet.of([bad.range(tr.state.doc.line(line).from)]) : RangeSet.empty;
    }
    return next;
  },
  provide: (f) => gutterLineClass.from(f),
});

/** Draws the number of the line that has a mistake in red. */
export const mistakeMark = (): Extension => field;

export const markMistake = (view: EditorView, mistake: { line: number } | null) => view.dispatch({ effects: setLine.of(mistake?.line ?? null) });

/** Puts the cursor on the first letter of a line, in the middle of the view. */
export function goToLine(view: EditorView, line: number) {
  const { from, text } = view.state.doc.line(Math.min(line, view.state.doc.lines));
  const at = from + (/^\s*/.exec(text)?.[0].length ?? 0);
  view.dispatch({ selection: { anchor: at }, effects: EditorView.scrollIntoView(at, { y: "center" }) });
  view.focus();
}
