import { useDeferredValue, useImperativeHandle, useMemo, useRef, useState, type KeyboardEvent, type ReactNode, type Ref, type RefObject } from "react";
import CodeMirror from "@uiw/react-codemirror";
import { markdown } from "@codemirror/lang-markdown";
import { Prec, type Extension } from "@codemirror/state";
import { EditorView, keymap, placeholder as shownWhenEmpty } from "@codemirror/view";
import { ArrowRight, Bold, Code, Heading, Image, Italic, Link, List, ListOrdered, Minus, Quote, Shapes, Table, X, type LucideIcon } from "lucide-react";

import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button, IconButton } from "@/components/ui/button";
import { FindRow } from "@/components/ui/code-bar";
import { LinkWindow, type NewLink } from "@/components/ui/document-link";
import { ShowAs } from "@/components/ui/document-parts";
import { useIsMobile } from "@/hooks/useIsMobile";
import { editorLook } from "@/lib/documentLook";
import { addLink, addPicture, countCharacters, countWords, markdownTools, pressEnter, wordsToLink, type MarkdownTool, type Writing } from "@/lib/documentMarkdown";
import { searching } from "@/lib/documentSearch";
import type { ResolvedRef } from "@/lib/entityRefs";
import { useFindRow } from "@/lib/useFindRow";
import { useLatest } from "@/lib/useLatest";
import type { LinkTarget } from "@/lib/useLinkSearch";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";

type View = "write" | "both" | "read";

export interface NewPicture {
  name: string;
  address: string;
}

interface MarkdownEditorProps {
  value: string;
  onChange: (value: string) => void;
  /** Shows the text as people see it, with nothing to change it. */
  readOnly?: boolean;
  /** How high the writing area is at least. It grows with the text, then scrolls. "100%" fills its place. */
  minHeight?: string;
  placeholder?: string;
  /** What is written here, read out as the name of the text. */
  label: string;
  /** The most characters this place takes. Nothing is cut: the page keeps Save off while there are more. */
  max?: number;
  /** The text as it was last saved. With it, the editor says whether there is something to save. */
  saved?: string;
  /** Saving is still going on. */
  busy?: boolean;
  /** What \u2318S does. */
  onSave?: () => void;
  /** What this person linked to or opened last, offered when a link is added. */
  recent?: LinkTarget[];
  /** Asks for a picture. Without it there is no Picture button. */
  onPicture?: () => Promise<NewPicture | null>;
  /** The values that a prompt asks for, drawn as small signs in the preview. */
  values?: string[];
  /** For a page with buttons of its own that work on the text. */
  hold?: Ref<EditorHold>;
}

export interface EditorHold {
  /** Puts text where the cursor is, in place of what is selected. */
  insert: (text: string) => void;
  /** Goes to the first place that has these words, and selects them. */
  show: (words: string) => void;
}

/**
 * The one place to write Markdown. Plain typing is enough; the buttons write
 * the marks. The text stays Markdown throughout, because agents read and write
 * it as that.
 */
export function MarkdownEditor(props: MarkdownEditorProps) {
  const { value, readOnly = false } = props;
  if (!readOnly) return <Writer {...props} />;
  return (
    <div className="h-full overflow-y-auto rounded-md border bg-card px-4.5 py-4">
      {value.trim() ? <MarkdownRenderer content={value} bare /> : <p className="text-muted-foreground">Nothing is written here yet.</p>}
    </div>
  );
}

function Writer({ value, onChange, minHeight = "400px", placeholder = "Start writing. Plain text is fine.", label, max, saved, busy, onSave, recent, onPicture, values, hold }: MarkdownEditorProps) {
  const { view, views, setView } = useViews();
  const viewRef = useRef<EditorView | null>(null);
  const [linking, setLinking] = useState<string | null>(null);
  const [refs, setRefs] = useState<Map<string, ResolvedRef>>(NO_REFS);
  const help = useHelp(value);
  const find = useFindRow(viewRef, true, () => {});
  const edit = (change: (w: Writing) => Writing | null) => {
    if (viewRef.current) applyEdit(viewRef.current, change);
    viewRef.current?.focus();
  };
  useHold(hold, edit, () => setView("write"));
  const askForLink = () => { if (viewRef.current) setLinking(wordsToLink(writingIn(viewRef.current))); };
  const picture = onPicture && (() => void onPicture().then((made) => edit((w) => made && addPicture(w, made))));
  const extensions = useExtensions({ label, placeholder, onLink: askForLink, onSave, onFind: find.show, onSearch: find.setSearch });
  const writes = view !== "read";

  const link = ({ target, ...made }: NewLink) => {
    setLinking(null);
    if (target) setRefs((known) => new Map(known).set(made.address, { urn: made.address, type: target.kind, label: target.name, exists: true, accessible: true }));
    // The window gives the cursor back to what opened it first.
    setTimeout(() => edit((w) => addLink(w, made)));
  };

  return (
    <div ref={find.boxRef} className={cn("@container flex w-full min-w-0 flex-col overflow-hidden rounded-md border border-input bg-card focus-within:border-ring", minHeight === "100%" && "h-full")}>
      <div className="flex flex-none items-center gap-0.5 p-1 max-md:order-2 max-md:overflow-x-auto max-md:border-t md:flex-wrap md:border-b">
        <ShowAs label="View" value={view} onChange={setView} options={views} />
        {writes && <Tools onTool={(tool) => edit(markdownTools[tool])} onLink={askForLink} onPicture={picture} help={help} />}
      </div>
      {writes && <Above help={help} find={find} onBack={() => viewRef.current?.focus()} />}
      <Panes view={view} minHeight={minHeight} preview={<Preview value={value} refs={refs} values={values} beside={view === "both"} />}>
        <CodeMirror
          className="flex flex-[1_0_auto] flex-col"
          value={value}
          extensions={extensions}
          theme="none"
          basicSetup={PLAIN}
          indentWithTab={false}
          onChange={(next) => { help.wrote(value); onChange(next); }}
          onCreateEditor={(made) => { viewRef.current = made; }}
        />
      </Panes>
      <Foot value={value} max={max} saved={saved} busy={busy} />
      {linking !== null && <LinkWindow words={linking} recent={recent} onAdd={link} onClose={() => setLinking(null)} />}
    </div>
  );
}

/** What is shown of the text, and what else can be. */
function useViews() {
  const phone = useIsMobile();
  const [chosen, setView] = useState<View>("write");
  // Two panes on a phone would be a word a line each.
  if (!phone) return { view: chosen, views: VIEWS, setView };
  return { view: chosen === "both" ? "read" as const : chosen, views: VIEWS.filter((v) => v.value !== "both"), setView };
}

/** What stands over the text while somebody writes: help, and the row to search in it. */
function Above({ help, find, onBack }: { help: ReturnType<typeof useHelp>; find: ReturnType<typeof useFindRow>; onBack: () => void }) {
  return (
    <>
      {help.open && <Help onClose={() => { help.set(false); onBack(); }} />}
      {find.open && <FindRow search={find.search} onLook={find.look} onStep={find.step} onClose={find.hide} onReplace={find.replace} />}
    </>
  );
}

/** The text to write in, the text as people see it, or both. */
function Panes({ view, minHeight, preview, children }: { view: View; minHeight: string; preview: ReactNode; children: ReactNode }) {
  return (
    <div className={cn("grid min-h-0 grid-cols-[minmax(0,1fr)] grid-rows-[minmax(0,1fr)]", view === "both" && "grid-cols-2", minHeight === "100%" ? "flex-1" : "max-h-[max(70dvh,var(--least))] min-h-(--least) max-md:max-h-85 max-md:min-h-[min(var(--least),21.25rem)]")} style={{ "--least": minHeight } as React.CSSProperties}>
      {/* Kept while the preview shows, so the cursor, the place and undo are still there on the way back. */}
      <div className={cn("flex min-w-0 flex-col overflow-y-auto [--editor-size:var(--size-code)] max-md:[--editor-size:var(--size-field)]", view === "read" && "hidden")}>{children}</div>
      {view !== "write" && preview}
    </div>
  );
}

/** What a page can do with the text from outside. The text is shown to write in first. */
function useHold(hold: Ref<EditorHold> | undefined, edit: (change: (w: Writing) => Writing | null) => void, write: () => void) {
  // A window that asked something gives the cursor back to its button first.
  const later = useLatest((change: (w: Writing) => Writing | null) => {
    write();
    setTimeout(() => edit(change));
  });
  useImperativeHandle(hold, () => ({
    insert: (text) => later.current(({ text: all, from, to }) => ({ text: all.slice(0, from) + text + all.slice(to), from: from + text.length, to: from + text.length })),
    show: (words) => later.current((w) => {
      const at = w.text.indexOf(words);
      return at < 0 ? null : { text: w.text, from: at, to: at + words.length };
    }),
  }), [later]);
}

const NO_REFS = new Map<string, ResolvedRef>();
const VIEWS: { value: View; label: string }[] = [
  { value: "write", label: "Write" },
  { value: "both", label: "Side by side" },
  { value: "read", label: "Preview" },
];
const PLAIN = { lineNumbers: false, foldGutter: false, highlightActiveLine: false, highlightActiveLineGutter: false, bracketMatching: false, closeBrackets: false, autocompletion: false, indentOnInput: false, searchKeymap: false, highlightSelectionMatches: false, syntaxHighlighting: false };

/** Its own height comes from its text, and the pane around it scrolls. */
const PAPER = EditorView.theme({
  "&": { flex: "1 0 auto" },
  ".cm-scroller": { flex: "1 0 auto", height: "auto" },
  ".cm-content": { alignSelf: "stretch", padding: "14px 0" },
  ".cm-line": { padding: "0 16px" },
});

/** Help is open for a text that is still empty, until this person decides. */
function useHelp(value: string) {
  const [asked, setAsked] = useState<boolean | null>(null);
  const [startedEmpty, setStartedEmpty] = useState<boolean | null>(null);
  return {
    open: asked ?? startedEmpty ?? !value.trim(),
    set: setAsked,
    /** The first change says what this text was before anyone wrote in it here. */
    wrote: (before: string) => setStartedEmpty((was) => was ?? !before.trim()),
  };
}

const writingIn = (view: EditorView): Writing => {
  const { from, to } = view.state.selection.main;
  return { text: view.state.doc.toString(), from, to };
};

/** Makes the smallest change that gives the new text, as one step to undo. */
function applyEdit(view: EditorView, change: (w: Writing) => Writing | null): boolean {
  const now = writingIn(view);
  const next = change(now);
  if (!next) return false;
  const most = Math.min(now.text.length, next.text.length);
  let start = 0;
  while (start < most && now.text[start] === next.text[start]) start++;
  let end = 0;
  while (end < most - start && now.text[now.text.length - 1 - end] === next.text[next.text.length - 1 - end]) end++;
  view.dispatch({
    changes: { from: start, to: now.text.length - end, insert: next.text.slice(start, next.text.length - end) },
    selection: { anchor: next.from, head: next.to },
    scrollIntoView: true,
    userEvent: "input.format",
  });
  return true;
}

interface Hooks {
  label: string;
  placeholder: string;
  onLink: () => void;
  onSave?: () => void;
  onFind: () => void;
  onSearch: Parameters<typeof searching>[0];
}

function useExtensions(hooks: Hooks): Extension[] {
  const { label, placeholder } = hooks;
  const latest = useLatest(hooks);
  return useMemo(() => {
    const run = (what: (h: Hooks) => (() => void) | undefined) => () => {
      const work = what(latest.current);
      work?.();
      return work !== undefined;
    };
    return [
      markdown({ addKeymap: false }),
      EditorView.lineWrapping,
      // Before the shared look, whose margins are those of code with line numbers.
      PAPER,
      editorLook(),
      shownWhenEmpty(placeholder),
      EditorView.contentAttributes.of({ spellcheck: "true", autocapitalize: "sentences", "aria-label": label }),
      searching((search) => latest.current.onSearch(search)),
      Prec.high(keymap.of([
        { key: "Mod-b", run: (v) => applyEdit(v, markdownTools.bold) },
        { key: "Mod-i", run: (v) => applyEdit(v, markdownTools.italic) },
        { key: "Mod-k", run: run((h) => h.onLink) },
        { key: "Mod-f", run: run((h) => h.onFind) },
        { key: "Mod-s", run: run((h) => h.onSave) },
        { key: "Enter", run: (v) => applyEdit(v, pressEnter) },
      ])),
    ];
  }, [label, placeholder, latest]);
}

interface Tool {
  id: MarkdownTool | "link" | "picture";
  icon: LucideIcon;
  label: string;
  /** Shown beside the icon where there is room. */
  named?: boolean;
  keys?: string;
}
const TOOLS: Tool[][] = [
  [{ id: "bold", icon: Bold, label: "Bold", keys: "Meta+B" }, { id: "italic", icon: Italic, label: "Italic", keys: "Meta+I" }, { id: "heading", icon: Heading, label: "Heading" }],
  [{ id: "bullets", icon: List, label: "Bullet list" }, { id: "numbers", icon: ListOrdered, label: "Numbered list" }, { id: "quote", icon: Quote, label: "Quote" }],
  [
    { id: "link", icon: Link, label: "Link", named: true, keys: "Meta+K" }, { id: "table", icon: Table, label: "Table", named: true }, { id: "picture", icon: Image, label: "Picture", named: true },
    { id: "diagram", icon: Shapes, label: "Diagram", named: true }, { id: "code", icon: Code, label: "Code" }, { id: "line", icon: Minus, label: "Dividing line" },
  ],
];

interface ToolsProps {
  onTool: (tool: MarkdownTool) => void;
  onLink: () => void;
  onPicture?: () => void;
  help: ReturnType<typeof useHelp>;
}

/** One stop for Tab, so that the text is near; the arrows go from button to button. */
function Tools({ onTool, onLink, onPicture, help }: ToolsProps) {
  const row = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState("bold");
  const stop = (id: string) => ({ "data-tool": id, tabIndex: at === id ? 0 : -1, onFocus: () => setAt(id) });
  const press = (id: Tool["id"]) => {
    if (id === "link") onLink();
    else if (id === "picture") onPicture?.();
    else onTool(id);
  };
  const shown = TOOLS.map((group) => group.filter((t) => t.id !== "picture" || onPicture));
  return (
    <div ref={row} role="toolbar" aria-label="Formatting" className="flex flex-none items-center gap-px md:flex-wrap" onKeyDown={(e) => moveAlong(e, row)}>
      {shown.map((group, i) => (
        <div key={i} className="flex items-center gap-px">
          <span aria-hidden className="mx-1 h-5 w-px bg-border" />
          {group.map((tool) => (
            <IconButton key={tool.id} label={tool.label} aria-keyshortcuts={tool.keys} className={cn("flex-none", tool.named && "@4xl:w-auto @4xl:gap-1.5 @4xl:px-2")} onClick={() => press(tool.id)} {...stop(tool.id)}>
              <tool.icon aria-hidden />{tool.named && <span aria-hidden className="hidden @4xl:inline">{tool.label}</span>}
            </IconButton>
          ))}
        </div>
      ))}
      <Button type="button" variant="ghost" className="flex-none aria-expanded:bg-selected aria-expanded:text-link" aria-expanded={help.open} onClick={() => help.set(!help.open)} {...stop("help")}>Help</Button>
    </div>
  );
}

function moveAlong(e: KeyboardEvent, row: RefObject<HTMLDivElement | null>) {
  const buttons = [...(row.current?.querySelectorAll<HTMLElement>("[data-tool]") ?? [])];
  const now = buttons.findIndex((b) => b === document.activeElement);
  const next = { ArrowRight: now + 1, ArrowLeft: now - 1, Home: 0, End: buttons.length - 1 }[e.key];
  if (next === undefined || now < 0) return;
  e.preventDefault();
  buttons[(next + buttons.length) % buttons.length]?.focus();
}

const EXAMPLES = [
  ["**bold**", <strong key="b">bold</strong>],
  ["*italic*", <em key="i">italic</em>],
  ["## Heading", <span key="h" className="text-base font-semibold">Heading</span>],
  ["- item", "\u2022 item"],
  ["1. step", "1. step"],
  ["> quote", "a quoted line"],
] as const;

function Help({ onClose }: { onClose: () => void }) {
  return (
    <div className="flex-none border-b bg-background px-3.5 py-2.5">
      <div className="flex items-start justify-between gap-2">
        <p className="font-semibold">Type these, or select words and press a button</p>
        <IconButton label="Close help" className="-my-1.5 -mr-1.5" onClick={onClose}><X aria-hidden /></IconButton>
      </div>
      <ul className="mt-1.5 grid grid-cols-[repeat(auto-fit,minmax(min(12.5rem,100%),1fr))] gap-x-4 gap-y-1.5">
        {EXAMPLES.map(([typed, seen]) => (
          <li key={typed} className="flex items-center gap-2.5"><code className="font-mono text-code">{typed}</code><ArrowRight aria-label="becomes" className="size-3.5 shrink-0 text-muted-foreground" /><span>{seen}</span></li>
        ))}
      </ul>
    </div>
  );
}

function Preview({ value, refs, values, beside }: { value: string; refs: Map<string, ResolvedRef>; values?: string[]; beside: boolean }) {
  const text = useDeferredValue(value);
  return (
    <div role="region" aria-label="Preview" tabIndex={0} className={cn("min-w-0 overflow-y-auto px-4 py-3.5 focus-visible:-outline-offset-2", beside && "border-l")}>
      {text.trim() ? <MarkdownRenderer content={text} bare refs={refs.size > 0 ? refs : undefined} values={values} /> : <p className="text-muted-foreground">What you write shows here as people will see it.</p>}
    </div>
  );
}

function sayState(value: string, saved: string | undefined, busy: boolean | undefined): string {
  if (busy) return "Saving\u2026";
  if (saved === undefined) return "";
  return value === saved ? "Saved" : "Unsaved changes";
}

function Foot({ value, max, saved, busy }: Pick<MarkdownEditorProps, "value" | "max" | "saved" | "busy">) {
  const text = useDeferredValue(value);
  const words = useMemo(() => countWords(text), [text]);
  return (
    <div className="flex flex-none flex-wrap items-center gap-x-2.5 gap-y-1 border-t px-3 py-1.5 text-muted-foreground max-md:order-3">
      <span role="status">{sayState(value, saved, busy)}</span>
      <span className="flex-1" />
      <span>{plural(words, "word")}</span>
      {max !== undefined && <Room used={countCharacters(value)} max={max} />}
    </div>
  );
}

/** Said once four fifths of the room is used. */
function Room({ used, max }: { used: number; max: number }) {
  if (used > max) return <span role="alert" className="font-semibold text-destructive">{sayCount(used - max)} characters over the limit of {sayCount(max)}</span>;
  return used > max * 0.8 ? <span>{sayCount(max - used)} characters left</span> : null;
}
