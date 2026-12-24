import { lazy, Suspense, useCallback, useId, useMemo, useRef, useState, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { ShowAs, useCopyText } from "@/components/ui/document-parts";
import { Loading, Note } from "@/components/ui/say";
import { ViewerEmpty, ViewerFrame, ViewerSays } from "@/components/ui/viewer";
import { ViewerFind } from "@/components/ui/viewer-find";
import { JsonTree, rowId } from "./json/JsonTree";
import { pathInWords, valueAtPath, type JsonValue } from "./json/model";
import { useJsonTree, useTreeKeys } from "./json/useJsonTree";

const CodeView = lazy(() => import("./CodeRenderer").then((m) => ({ default: m.CodeRenderer })));

type View = "outline" | "text";

const VIEWS: { value: View; label: string }[] = [{ value: "outline", label: "Outline" }, { value: "text", label: "As written" }];

interface JsonRendererProps {
  content: string;
  fileName?: string;
}

type Parsed = { value: JsonValue } | { mistake: string };

function parse(content: string): Parsed {
  try {
    return { value: JSON.parse(content) as JsonValue };
  } catch (err) {
    return { mistake: err instanceof Error ? err.message : String(err) };
  }
}

/** A JSON document: names and values that open, or its text as it was written. */
export function JsonRenderer({ content, fileName }: JsonRendererProps) {
  const parsed = useMemo(() => parse(content), [content]);
  const [view, setView] = useState<View>("outline");
  // Choosing draws the other view in place of this one, and the choice with it.
  const [chose, setChose] = useState(false);
  const show = (next: View) => {
    setChose(true);
    setView(next);
  };
  const name = fileName || "JSON";
  if (content.trim() === "") return <ViewerFrame name={name}><ViewerEmpty /></ViewerFrame>;
  const lead = <ShowAs key={view} label="Shown as" value={view} onChange={show} options={VIEWS} focus={chose} />;

  if (view === "text") return <AsWritten content={content} parsed={parsed} fileName={fileName} name={name} lead={lead} />;
  if ("mistake" in parsed) {
    const line = /line (\d+)/.exec(parsed.mistake)?.[1];
    return (
      <ViewerFrame name={name} tools={lead}>
        <ViewerSays error title="This is not valid JSON" details={parsed.mistake} actions={<Button type="button" onClick={() => show("text")}>See it as written</Button>}>
          There is a mistake in it{line && ` near line ${line}`}. The text is still shown under As written.
        </ViewerSays>
      </ViewerFrame>
    );
  }
  return <Outline name={name} data={parsed.value} lead={lead} />;
}

function Outline({ name, data, lead }: { name: string; data: JsonValue; lead: ReactNode }) {
  const id = useId();
  const tree = useJsonTree(data);
  const box = useRef<HTMLDivElement>(null);
  const scroll = useRef<(index: number) => void>(() => {});
  const onScroller = useCallback((show: (index: number) => void) => { scroll.current = show; }, []);
  const bring = useCallback((index: number) => scroll.current(index), []);
  const onKeyDown = useTreeKeys(tree, bring);
  const chosenAt = tree.visible.findIndex((n) => n.path === tree.selected);
  return (
    <ViewerFrame
      name={name}
      note={tree.truncated && <Note>This file is too long to show in full here. The first part is shown. All of it is under As written.</Note>}
      tools={<>
        {lead}
        <ViewerFind label="Find a name or value" value={tree.query} onChange={tree.look} at={tree.at + 1} count={tree.matchCount} onStep={tree.step} />
        <span className="ml-auto flex">
          <Button type="button" variant="ghost" onClick={tree.closeAll}>Close all</Button>
          <Button type="button" variant="ghost" onClick={tree.openAll}>Open all</Button>
        </span>
      </>}
      bodyRef={box}
      bodyClass="py-1.5"
      bodyProps={{ role: "tree", "aria-label": "JSON document", onKeyDown, "aria-activedescendant": chosenAt >= 0 ? rowId(id, chosenAt) : undefined }}
      foot={<Chosen data={data} path={tree.selected} words={pathInWords(tree.nodes, tree.selected)} />}
    >
      <JsonTree id={id} tree={tree} box={box} onScroller={onScroller} />
    </ViewerFrame>
  );
}

/** Where the chosen value is, and the two things to copy of it. */
function Chosen({ data, path, words }: { data: JsonValue; path: string; words: string }) {
  const value = useCopyText(useMemo(() => valueAtPath(data, path), [data, path]), "the value", "Copy value");
  const where = useCopyText(path, "the path", "Copy path");
  return (
    <>
      <span className="min-w-0 flex-[1_1_10rem] font-mono wrap-anywhere" title={path}>{words || "All of the file"}</span>
      <span className="flex">{value.button}{where.button}</span>
      {(value.refused || where.refused) && <div className="basis-full pb-2">{value.refused || where.refused}</div>}
    </>
  );
}

/** The text, which can also be laid out line by line when it came on one. */
function AsWritten({ content, parsed, fileName, name, lead }: { content: string; parsed: Parsed; fileName?: string; name: string; lead: ReactNode }) {
  const [tidy, setTidy] = useState(false);
  const tidied = useMemo(() => ("value" in parsed ? JSON.stringify(parsed.value, null, 2) : content), [parsed, content]);
  const tools = tidied !== content.trim() && (
    <Button type="button" variant="ghost" aria-pressed={tidy} className="aria-pressed:bg-selected aria-pressed:text-link" onClick={() => setTidy(!tidy)}>One value on each line</Button>
  );
  return (
    <Suspense fallback={<ViewerFrame name={name} tools={lead}><Loading label="Opening the text" className="px-4" /></ViewerFrame>}>
      <CodeView content={tidy ? tidied : content} language="json" fileName={fileName} lead={<>{lead}{tools}</>} />
    </Suspense>
  );
}
