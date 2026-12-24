import { useCallback, useDeferredValue, useEffect, useImperativeHandle, useMemo, useRef, useState, type KeyboardEvent, type ReactNode, type Ref, type RefObject } from "react";
import CodeMirror from "@uiw/react-codemirror";
import { css } from "@codemirror/lang-css";
import { EditorState, type Extension } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { Copy, Search as SearchIcon, Sparkles, WrapText } from "lucide-react";

import { BarButton, EditorBar, EditorStrip, FindRow, type EditorSaying } from "@/components/ui/code-bar";
import { codeMirrorExtensions } from "@/lib/codemirror";
import { lineMarking, linePicking, markLines, selectedLinesListener, type SelectedLines } from "@/lib/codemirrorLines";
import { sourceLanguage, type SourceLanguage } from "@/lib/documentLanguage";
import { editorLook } from "@/lib/documentLook";
import { goToLine, markMistake, mistakeMark } from "@/lib/documentMark";
import { CHECKED_UP_TO, checkedFor, findMistake, type Mistake } from "@/lib/documentMistakes";
import { searching, type Search } from "@/lib/documentSearch";
import { useFindRow } from "@/lib/useFindRow";
import { useLatest } from "@/lib/useLatest";
import { tidy } from "@/lib/documentTidy";
import { formatBytes } from "@/lib/format";
import { formatErrorMessage, overflowsEditor } from "@/lib/sourceFormat";
import { useCopy } from "@/lib/useCopy";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";

/** What a page can ask of the editor. */
export interface SourceEditorHandle {
  focus: () => void;
  goToLine: (line: number) => void;
}

interface SourceEditorProps {
  content: string;
  contentType: string;
  fileName?: string;
  onChange: (value: string) => void;
  /** Lines to mark and scroll to, as the script page's Flow tab asks for when a
   * card is opened (#1906). */
  markedLines?: number[];
  /** Reports the lines the reader selects, or null. */
  onSelectLines?: (lines: SelectedLines | null) => void;
  /** To read, not to write in. */
  readOnly?: boolean;
  /** Runs on ⌘S, where the page has a Save. */
  onSave?: () => void;
  /** Makes a press on a line, or Enter, choose it: for pointing at lines, in a text that is only read. */
  onPickLine?: (line: number) => void;
  /** More actions of the page, after its own. */
  tools?: ReactNode;
  /** Fills the box it is in, without a border of its own. */
  fill?: boolean;
  ref?: Ref<SourceEditorHandle>;
}

const FILL = { className: "absolute inset-0", height: "100%" };
const OWN_HEIGHT = { minHeight: "300px", maxHeight: "calc(100dvh - 280px)" };
const BASIC = { searchKeymap: false, lintKeymap: false, highlightSelectionMatches: false, syntaxHighlighting: false } as const;

/**
 * A file's text, to read or to write in: find and replace, tidying up, and the
 * first mistake named with its line. What it is written in comes from the
 * shared table of file types, so the editor and the viewer always agree.
 *
 * Tidying is an ordinary edit: the document is changed, undo takes it back, and
 * nothing is stored until the page saves it.
 */
export function SourceEditor({ content, contentType, fileName, onChange, markedLines, onSelectLines, readOnly, onSave, onPickLine, tools, fill = false, ref }: SourceEditorProps) {
  const canWrite = !readOnly;
  const picking = onPickLine !== undefined;
  const viewRef = useRef<EditorView | null>(null);
  const hostRef = useRef<HTMLDivElement>(null);
  const goRef = useRef<HTMLButtonElement>(null);
  const language = useMemo(() => sourceLanguage(contentType, fileName), [contentType, fileName]);
  const { wrap, toggleWrap, decideWrap } = useOpeningWrap(viewRef, hostRef, content);
  const mistake = useMistake(viewRef, content, language, canWrite);
  const [saying, setSaying] = useState<EditorSaying | null>(null);
  const { tidying, runTidy } = useTidy(viewRef, language.tidy, setSaying);
  const find = useFindRow(viewRef, canWrite, (text) => setSaying({ text }));
  const extensions = useExtensions({ language, fileName, canWrite, wrap, onSelectLines, onSearch: find.setSearch, onPickLine });
  const go = (line: number) => viewRef.current && goToLine(viewRef.current, line);

  useImperativeHandle(ref, () => ({ focus: () => viewRef.current?.focus(), goToLine: go }));
  useEffect(() => () => { viewRef.current = null; }, []);
  useEffect(() => {
    // A line that was just pressed is in view: the text must not jump under the pointer.
    if (viewRef.current && markedLines) markLines(viewRef.current, markedLines, !picking);
  }, [markedLines, picking]);

  return (
    <div ref={find.boxRef} onKeyDown={(e) => onShortcut(e, { f: find.show, s: onSave })} className={cn("flex min-h-0 min-w-0 flex-col bg-card", fill ? "flex-1" : "overflow-hidden rounded-md border")}>
      <Bar viewRef={viewRef} find={find} wrap={wrap} onWrap={toggleWrap} empty={!content.trim()} say={setSaying} tools={tools}
        tidying={tidying} onTidy={canWrite && language.tidy && (() => (mistake ? goRef.current?.focus() : void runTidy()))} />
      {find.open && <FindRow search={find.search} onLook={find.look} onStep={find.step} onClose={find.hide} onReplace={canWrite ? find.replace : undefined} />}
      <div ref={hostRef} className={cn("min-h-0 [--editor-size:var(--size-code)] max-md:[--editor-size:var(--size-field)]", fill && "relative flex-1")}>
        <CodeMirror
          value={content}
          extensions={extensions}
          theme="none"
          basicSetup={BASIC}
          editable={canWrite || picking}
          onChange={(value) => {
            setSaying(null);
            onChange(value);
          }}
          onCreateEditor={(view) => {
            viewRef.current = view;
            markMistake(view, mistake);
            if (markedLines) markLines(view, markedLines);
            decideWrap();
          }}
          {...(fill ? FILL : OWN_HEIGHT)}
        />
      </div>
      <Strip content={content} language={language} canWrite={canWrite} mistake={mistake} saying={saying} goRef={goRef} onGo={go} />
    </div>
  );
}

interface BarProps {
  viewRef: RefObject<EditorView | null>;
  find: ReturnType<typeof useFindRow>;
  wrap: boolean;
  onWrap: () => void;
  empty: boolean;
  say: (saying: EditorSaying) => void;
  tools?: ReactNode;
  tidying: boolean;
  /** Where a mistake is already named, tidying goes to it: it would stop there. */
  onTidy?: false | (() => void);
}

function Bar({ viewRef, find, wrap, onWrap, empty, say, tools, tidying, onTidy }: BarProps) {
  return (
    <EditorBar label="Code">
      <BarButton ref={find.buttonRef} aria-expanded={find.open} onClick={find.open ? find.hide : find.show}>
        <SearchIcon aria-hidden />Find<kbd aria-hidden className="ml-1 font-mono text-xs text-muted-foreground max-md:hidden">⌘F</kbd>
      </BarButton>
      {onTidy && <BarButton disabled={tidying || empty} onClick={onTidy}><Sparkles aria-hidden />Tidy up</BarButton>}
      <BarButton aria-pressed={wrap} aria-label="Wrap lines" onClick={onWrap}><WrapText aria-hidden /><span>Wrap<span className="max-md:hidden"> lines</span></span></BarButton>
      {tools}
      <span className="flex-1" />
      <CopyAll viewRef={viewRef} empty={empty} onRefused={() => say({ text: "It could not be copied. It is selected, so copy it yourself.", failed: true })} />
    </EditorBar>
  );
}

/** Runs what a page or the editor has for ⌘ and a letter. The browser keeps the rest. */
function onShortcut(e: KeyboardEvent, runs: Record<string, (() => void) | undefined>) {
  const run = (e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey ? runs[e.key] : undefined;
  if (!run) return;
  e.preventDefault();
  run();
}

/** Copies the whole file. Where the browser refuses, the text is left selected. */
function CopyAll({ viewRef, empty, onRefused }: { viewRef: RefObject<EditorView | null>; empty: boolean; onRefused: () => void }) {
  const { copied, copy } = useCopy();
  const refused = useLatest(onRefused);
  useEffect(() => {
    const view = viewRef.current;
    if (copied !== "no" || !view) return;
    view.dispatch({ selection: { anchor: 0, head: view.state.doc.length } });
    view.focus();
    refused.current();
  }, [viewRef, copied, refused]);
  return <BarButton done={copied === "yes" && "Copied"} disabled={empty} onClick={() => copy(viewRef.current?.state.doc.toString() ?? "")}><Copy aria-hidden />Copy</BarButton>;
}

interface ExtensionInput {
  language: SourceLanguage;
  fileName?: string;
  canWrite: boolean;
  wrap: boolean;
  onSelectLines?: (lines: SelectedLines | null) => void;
  onSearch: (search: Search) => void;
  onPickLine?: (line: number) => void;
}

function useExtensions({ language, fileName = "Source", canWrite, wrap, onSelectLines, onSearch, onPickLine }: ExtensionInput): Extension[] {
  const select = useLatest(onSelectLines);
  const pick = useLatest(onPickLine);
  const picking = onPickLine !== undefined;
  return useMemo(() => [
    ...(language.mode === "css" ? [css()] : codeMirrorExtensions(language.mode)),
    editorLook(),
    mistakeMark(),
    lineMarking(),
    selectedLinesListener((lines) => select.current?.(lines)),
    searching(onSearch),
    EditorView.contentAttributes.of({ "aria-label": fileName ?? "File content", tabindex: "0", ...(canWrite ? {} : { "aria-readonly": "true", inputmode: "none" }) }),
    ...(picking ? [linePicking((line) => pick.current?.(line))] : []),
    ...(canWrite ? [] : [EditorState.readOnly.of(true)]),
    ...(wrap ? [EditorView.lineWrapping] : []),
  ], [language, select, pick, picking, onSearch, fileName, canWrite, wrap]);
}

interface StripInput {
  content: string;
  language: SourceLanguage;
  canWrite: boolean;
  mistake: Mistake | null;
  saying: EditorSaying | null;
  goRef: Ref<HTMLButtonElement>;
  onGo: (line: number) => void;
}

function Strip({ content, language, canWrite, mistake, saying, goRef, onGo }: StripInput) {
  const checked = content.length > CHECKED_UP_TO ? "Too large to check for mistakes while you type" : checkedFor(language);
  return (
    <EditorStrip
      mistake={mistake}
      goRef={goRef}
      onGo={onGo}
      saying={saying ?? (canWrite ? { text: checked } : null)}
      about={aboutText(content, language)}
      keys={canWrite ? "Tab indents. Esc, then Tab, moves on." : undefined}
    />
  );
}

function aboutText(content: string, language: SourceLanguage): string {
  const lines = content ? content.split("\n").length : 0;
  return `${language.name} · ${plural(lines, "line")} · ${formatBytes(new Blob([content]).size)}`;
}

/** The first mistake in the text, on its line in the editor too. */
function useMistake(viewRef: RefObject<EditorView | null>, content: string, language: SourceLanguage, canWrite: boolean) {
  const text = useDeferredValue(content);
  const mistake = useMemo(() => (canWrite && text.length <= CHECKED_UP_TO ? findMistake(text, language) : null), [text, language, canWrite]);
  useEffect(() => {
    if (viewRef.current) markMistake(viewRef.current, mistake);
  }, [viewRef, mistake]);
  return mistake;
}

/**
 * Whether long lines wrap. It is undecided (and off) until the editor is first
 * laid out with a width, which for one in a hidden tab is when the tab is first
 * shown. Then it opens wrapped when the longest line is wider than the text
 * area, which is how an agent's page in a single line arrives. The button
 * decides it for good.
 */
function useOpeningWrap(viewRef: RefObject<EditorView | null>, hostRef: RefObject<HTMLDivElement | null>, content: string) {
  const [wrap, setWrap] = useState<boolean | null>(null);
  const contentRef = useLatest(content);

  const decideWrap = useCallback(() => {
    const view = viewRef.current;
    if (!view) return;
    const opens = opensWrapped(view, contentRef.current);
    if (opens !== null) setWrap((current) => current ?? opens);
  }, [viewRef, contentRef]);

  useEffect(() => {
    const host = hostRef.current;
    if (!host || wrap !== null) return;
    const observer = new ResizeObserver(() => decideWrap());
    observer.observe(host);
    decideWrap();
    return () => observer.disconnect();
  }, [hostRef, wrap, decideWrap]);

  const toggleWrap = useCallback(() => setWrap((current) => !current), []);
  return { wrap: wrap ?? false, toggleWrap, decideWrap };
}

/** Whether the editor should open wrapped, or null while it has no width to
 * judge by. The text area is the scroller's width less the line numbers. */
function opensWrapped(view: EditorView, text: string): boolean | null {
  const width = view.scrollDOM.clientWidth;
  if (width <= 0) return null;
  const gutters = view.dom.querySelector<HTMLElement>(".cm-gutters")?.offsetWidth ?? 0;
  return overflowsEditor(text, view.defaultCharacterWidth, width - gutters);
}

/**
 * Tidying up. The result goes into the editor as one change over the whole
 * document, so the editor's own listener reports it and undo takes it back. A
 * failure leaves the text as it was.
 */
function useTidy(viewRef: RefObject<EditorView | null>, how: SourceLanguage["tidy"], say: (saying: EditorSaying | null) => void) {
  const [tidying, setTidying] = useState(false);

  const attempt = async (view: EditorView, by: NonNullable<SourceLanguage["tidy"]>): Promise<EditorSaying | null> => {
    const before = view.state.doc.toString();
    const after = await tidy(before, by);
    // The editor went away while the text was being tidied.
    if (viewRef.current !== view) return null;
    if (view.state.doc.toString() !== before) return { text: "The text changed while it was being tidied, so nothing was tidied. Try again.", failed: true };
    if (after === before) return { text: by === "python" ? "No spacing to tidy. Nothing was changed." : "Already tidy. Nothing was changed." };
    view.dispatch({ changes: { from: 0, to: before.length, insert: after }, userEvent: "input.tidy" });
    return { text: "Tidied. Not saved yet." };
  };

  const runTidy = async () => {
    const view = viewRef.current;
    if (!view || !how) return;
    setTidying(true);
    say({ text: "Tidying…" });
    const result = await attempt(view, how).catch((err: unknown): EditorSaying => ({ text: formatErrorMessage(err), failed: true }));
    setTidying(false);
    say(result);
  };
  return { tidying, runTidy };
}
