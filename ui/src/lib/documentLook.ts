import { HighlightStyle, syntaxHighlighting } from "@codemirror/language";
import { type Extension } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { tags as t } from "@lezer/highlight";

// How an editor looks. Every color is one of the theme's, read when it is
// drawn, so an open editor follows a change between light and dark.

const color = (name: string) => `hsl(var(--${name}))`;

const FRAME = EditorView.theme({
  "&": { color: color("foreground"), backgroundColor: color("card") },
  "&.cm-focused": { outline: "none" },
  ".cm-scroller": { fontFamily: "var(--font-mono)", fontSize: "var(--editor-size)", lineHeight: "1.6" },
  ".cm-content": { caretColor: color("foreground"), padding: "10px 0" },
  ".cm-line": { padding: "0 14px 0 8px" },
  ".cm-cursor, .cm-dropCursor": { borderLeftColor: color("foreground") },
  ".cm-gutters": { backgroundColor: color("card"), color: color("muted-foreground"), border: "none" },
  ".cm-lineNumbers .cm-gutterElement": { padding: "0 6px 0 14px" },
  ".cm-gutterElement.cm-mistake": { color: color("destructive"), fontWeight: "700" },
  ".cm-activeLine, .cm-activeLineGutter": { backgroundColor: "transparent" },
  "&.cm-focused .cm-activeLine": { backgroundColor: `hsl(var(--muted) / 0.5)` },
  "&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection": { backgroundColor: `hsl(var(--primary) / 0.3)` },
  ".cm-marked-line, &.cm-focused .cm-activeLine.cm-marked-line": { backgroundColor: color("selected") },
  ".cm-foldPlaceholder": { backgroundColor: color("muted"), color: color("muted-foreground"), border: "none", padding: "0 6px" },
  ".cm-matchingBracket, &.cm-focused .cm-matchingBracket": { backgroundColor: `hsl(var(--primary) / 0.2)`, outline: "none" },
  ".cm-placeholder": { color: color("muted-foreground") },
  ".cm-found": { backgroundColor: `hsl(var(--warn) / 0.28)`, borderRadius: "2px" },
  ".cm-found-here": { outline: `2px solid ${color("warn")}` },
});

const WORDS = HighlightStyle.define([
  { tag: [t.keyword, t.bool, t.null, t.atom, t.modifier, t.operatorKeyword, t.tagName], color: color("link") },
  { tag: [t.string, t.special(t.string), t.attributeValue], color: color("ok") },
  { tag: [t.number, t.integer, t.float, t.color, t.unit], color: color("warn") },
  { tag: [t.comment, t.meta, t.processingInstruction], color: color("muted-foreground") },
  { tag: t.heading, fontWeight: "700" },
  { tag: t.strong, fontWeight: "700" },
  { tag: t.emphasis, fontStyle: "italic" },
  { tag: t.strikethrough, textDecoration: "line-through" },
  { tag: [t.link, t.url], color: color("link") },
  { tag: t.invalid, color: color("destructive") },
]);

export function editorLook(): Extension {
  return [FRAME, syntaxHighlighting(WORDS)];
}
