import { lazy, Suspense, useState } from "react";
import { Copy } from "lucide-react";

import type { PromptDetail, PromptValue } from "@/api/prompts/types";
import { SectionCard } from "@/components/patterns/SectionCard";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { Loading } from "@/components/ui/say";
import { copyText } from "@/lib/copyLink";

const MarkdownRenderer = lazy(() => import("@/components/renderers/MarkdownRenderer").then((m) => ({ default: m.MarkdownRenderer })));

const LONG = 1700;
const FIRST = 1500;

/** The first paragraphs, whole ones. */
export function startOf(text: string): string {
  let shown = "";
  for (const part of text.split("\n\n")) {
    if (shown && shown.length + part.length > FIRST) break;
    shown += `${shown && "\n\n"}${part}`;
  }
  return shown;
}

type As = "read" | "written";

/** The text of a prompt with its values marked, or as it is written. A long one starts folded. */
export function Told({ text, values, as = "read" }: { text: string; values: PromptValue[]; as?: As }) {
  const [all, setAll] = useState(false);
  const long = text.length > LONG;
  const shown = long && !all ? startOf(text) : text;
  return (
    <>
      {as === "read"
        ? <Suspense fallback={<Loading />}><MarkdownRenderer bare content={shown} values={values.map((v) => v.name)} /></Suspense>
        : <pre tabIndex={0} aria-label="Prompt text" className="font-mono text-code whitespace-pre-wrap wrap-anywhere outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring">{shown}</pre>}
      {long && <Button type="button" variant="link" className="justify-self-start px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show full text"}</Button>}
    </>
  );
}

/** What the assistant gets, to read or to copy. */
export function TextCard({ prompt }: { prompt: PromptDetail }) {
  const [as, setAs] = useState<As>("read");
  return (
    <SectionCard title="Prompt text">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <SegmentedControl label="Display" value={as} onChange={setAs} options={[{ value: "read", label: "Formatted", text: "Formatted" }, { value: "written", label: "Plain text", text: "Plain text" }]} />
          <Button type="button" variant="link" className="px-1" onClick={() => copyText(prompt.content, "The text")}><Copy aria-hidden />Copy text</Button>
        </div>
        <Told text={prompt.content} values={prompt.arguments} as={as} />
      </div>
    </SectionCard>
  );
}
