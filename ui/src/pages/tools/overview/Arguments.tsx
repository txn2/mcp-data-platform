import { useState } from "react";

import type { ToolPage } from "@/api/admin/hooks/tools";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { ShowAs } from "@/components/ui/document-parts";
import { sayCount } from "@/lib/values";
import { withCount } from "@/pages/connections/parts";
import { argsOf, rowsOf, sayKind, sayValue, type Arg, type ArgRow } from "../args";

const FIRST = 12;
const LONG = 220;

function sayNeeded(args: Arg[]): string {
  const needed = args.filter((a) => a.needed).length;
  if (needed === 0) return "All are optional";
  if (needed < args.length) return `${sayCount(needed)} needed, ${sayCount(args.length - needed)} optional`;
  return needed === 1 ? "It is needed" : `All ${sayCount(needed)} are needed`;
}

const sayMore = ({ fallback, choices, item, own }: Arg) => [
  fallback !== undefined && `Without it: ${sayValue(fallback)}.`,
  (choices ?? item?.choices) && `One of: ${(choices ?? item?.choices ?? []).join(", ")}.`,
  own && "The platform adds this one. The tool itself does not get it.",
].filter(Boolean).join(" ");

function About({ text, name }: { text: string; name: string }) {
  const [all, setAll] = useState(false);
  const long = text.length > LONG;
  return (
    <>
      <span className={long && !all ? "line-clamp-2" : "wrap-anywhere whitespace-pre-line"}>{text}</span>
      {long && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-label={`Show ${all ? "less" : "all"} of ${name}`} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all"}</Button>}
    </>
  );
}

function Row({ row: { arg, depth, path }, flat }: { row: ArgRow; flat: boolean }) {
  const more = sayMore(arg);
  return (
    <li className="border-b py-2 last:border-b-0" style={{ paddingLeft: `${flat ? 0 : Math.min(depth, 4) * 1.125}rem` }}>
      <span className="grid grid-cols-[minmax(0,1fr)] gap-0.5">
        <span className="flex flex-wrap items-baseline gap-x-2.5 gap-y-0.5">
          <code className="text-code font-semibold wrap-anywhere">{flat ? path : arg.name}</code>
          <span className="text-muted-foreground">{sayKind(arg)}</span>
          {arg.needed && <Badge variant="outline">Needed</Badge>}
        </span>
        {arg.about && <About text={arg.about} name={path} />}
        {more && <span className="text-muted-foreground wrap-anywhere">{more}</span>}
      </span>
    </li>
  );
}

function List({ args }: { args: Arg[] }) {
  const [words, setWords] = useState("");
  const [all, setAll] = useState(false);
  const rows = rowsOf(args);
  const find = words.trim().toLowerCase();
  const found = rows.filter(({ arg, path }) => `${path} ${arg.about}`.toLowerCase().includes(find));
  return (
    <>
      {rows.length > FIRST && <SearchInput value={words} onChange={(e) => setWords(e.target.value)} placeholder="Search arguments" aria-label="Search arguments" />}
      {found.length === 0 && <p className="text-muted-foreground">No argument matches.</p>}
      <ul aria-label="Arguments">{(all ? found : found.slice(0, FIRST)).map((row) => <Row key={row.path} row={row} flat={find !== ""} />)}</ul>
      {found.length > FIRST && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(found.length)}`}</Button>}
    </>
  );
}

const SHOWN = [{ value: "list", label: "List" }, { value: "json", label: "JSON" }] as const;

/** What an assistant sends with a call: the tool's own arguments, and those the platform adds. */
export function Arguments({ tool }: { tool: Pick<ToolPage, "arguments" | "added"> }) {
  const [shown, setShown] = useState<"list" | "json">("list");
  const args = argsOf(tool.arguments, tool.added);
  const own = args.filter((a) => !a.own);
  return (
    <SectionCard title={withCount("Arguments", args.length)}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
        {own.length === 0 && <p>The tool itself takes no arguments.{args.length > 0 && ` The platform adds ${args.length === 1 ? "one" : args.length === 2 ? "two" : sayCount(args.length)}.`}</p>}
        <div className="flex flex-wrap items-center justify-between gap-2">
          <ShowAs label="How the arguments are shown" value={shown} onChange={setShown} options={[...SHOWN]} />
          {shown === "list" && args.length > 0 && <span className="text-muted-foreground">{sayNeeded(args)}</span>}
        </div>
        {shown === "list" ? args.length > 0 && <List args={args} /> : <CodeBlock title="Arguments as JSON" text={JSON.stringify(tool.arguments ?? {}, null, 2)} language="JSON" />}
      </div>
    </SectionCard>
  );
}
