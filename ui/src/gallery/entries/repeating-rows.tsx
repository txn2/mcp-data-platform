import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Form } from "@/components/ui/form";
import { Rows, type RowsProps } from "@/components/ui/rows";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { filled, newRow, type Cell, type Row, type RowColumn } from "@/lib/rows";
import { nameAndValue } from "@/lib/rowsPaste";
import { LONG_NAME, type GalleryEntry } from "../types";

const VAR = /^[A-Z][A-Z0-9_]*$/;
const HOST = /^(\*\.)?([a-z0-9-]+\.)+[a-z]{2,}$/i;

const NAME: RowColumn = {
  id: "n", label: "Name", placeholder: "STORE_REGION", code: true, required: true, weight: 2,
  fix: (v) => v.toUpperCase().replace(/[\s-]+/g, "_"),
  check: (v) => (VAR.test(v) ? "" : "Use capital letters, numbers and _, such as STORE_REGION."),
};
const VARS: RowColumn[] = [NAME, { id: "v", label: "Value", code: true, weight: 3 }];
const ENVS: RowColumn[] = [
  { ...NAME, weight: 3 }, { id: "v", label: "Everywhere", code: true, weight: 2 },
  { id: "s", label: "Staging", placeholder: "Same", empty: "Same", code: true, weight: 2 }, { id: "p", label: "Live", placeholder: "Same", empty: "Same", code: true, weight: 2 },
];
const SITES: RowColumn[] = [{
  id: "h", label: "Site", placeholder: "www.example.com", code: true, required: true,
  fix: (v) => v.toLowerCase().replace(/^https?:\/\//, "").replace(/\/.*$/, ""),
  check: (v) => (HOST.test(v) ? "" : "Write only the name of the site, such as www.example.com or *.example.com."),
}];
const ASKS: RowColumn[] = [
  { id: "n", label: "Question", placeholder: "Which store?", required: true, weight: 3, max: 120 },
  { id: "t", label: "Answer is", type: "list", options: [{ value: "text", label: "Text" }, { value: "num", label: "A number" }, { value: "date", label: "A date" }, { value: "yes", label: "Yes or no" }] },
  { id: "q", label: "Required", type: "check" },
];

const VALUES: Cell[][] = [["STORE_REGION", "north"], ["OPEN_HOURS", "08:00-20:00"], ["SUPPORT_EMAIL", "help@example.com"], ["MAX_SHIFTS", "12"]];
const LONG: Cell[][] = [
  ["REGIONAL_OPERATIONS_AND_STORE_SUPPORT_REPORTING_DEFAULT_LANGUAGE_FOR_ALL_DISTRICTS", "https://reports.example.com/regional/operations/store-support?district=all&language=en&include=returns,exchanges,gift-cards&compare=last-year"],
  ...VALUES.slice(0, 2),
];
const QUESTIONS: Cell[][] = [["Which store?", "text", true], ["Which week?", "date", true], ["Include returns?", "yes", false]];
const many = (n: number): Cell[][] => Array.from({ length: n }, (_, i) => [`STORE_${String(i + 1).padStart(3, "0")}_REGION`, ["north", "south", "east", "west"][i % 4]!]);

const VARIABLES = { label: "Variables", one: "variable", columns: VARS, max: 200, split: nameAndValue, pasteHelp: "Lines such as NAME=value" };
const QUESTION_LIST = { label: "Questions it asks", one: "question", columns: ASKS, max: 20, ordered: true };

/** A form with the list in it, as a page would hold it. */
function Listed({ start, hint, ...list }: Omit<RowsProps, "rows" | "onChange" | "notify"> & { start: Cell[][]; hint?: string }) {
  const [rows, setRows] = useState<Row[]>(() => start.map((v) => newRow(list.columns, v)));
  const [said, setSaid] = useState<{ text: string; undo?: () => void } | null>(null);
  const save = () => {
    const kept = filled(list.columns, rows);
    setRows(kept);
    setSaid({ text: `Saved ${kept.length}` });
  };
  return (
    <Form aria-label={`Form of ${list.label}`} className="w-full" onSubmit={save}>
      <Rows {...list} rows={rows} onChange={setRows} notify={(text, undo) => setSaid({ text, undo })} />
      <div className="flex min-h-control flex-wrap items-center gap-2">
        {!list.readOnly && <Button type="submit">Save</Button>}
        {hint && !said && <span className="text-xs text-muted-foreground">{hint}</span>}
        {said && <span role="status">{said.text}</span>}
        {said?.undo && <Button type="button" variant="outline" onClick={() => { said.undo!(); setSaid(null); }}>Undo</Button>}
      </div>
    </Form>
  );
}

export const repeatingRows: GalleryEntry = {
  id: "repeating-rows",
  title: "Repeating rows",
  covers: ["rows", "rows-cell", "rows-paste"],
  use: "For a list the person writes themselves: variables, websites, the questions a prompt asks. It takes one row at a time, or a whole list pasted.",
  avoid: "To choose things the portal already knows, use the picker. For rules with patterns, use access rules.",
  specimens: [
    { name: "A name and a value", show: () => <Listed {...VARIABLES} start={VALUES} /> },
    { name: "Several settings, in order", show: () => <Listed {...QUESTION_LIST} start={QUESTIONS} /> },
    { name: "One value", show: () => <Listed label="Sites that may show our pages" one="site" columns={SITES} max={100} start={[["www.example.com"], ["intranet.example.com"], ["*.partner.example"]]} /> },
    { name: "A value for each environment", show: () => <Listed {...VARIABLES} label="Variables, by environment" columns={ENVS} start={VALUES.map((v, i) => [...v, i === 0 ? "test" : "", i === 3 ? "40" : ""])} pasteHelp="Lines such as NAME=value set the value for Everywhere. For the other columns, paste cells from a spreadsheet: name, everywhere, staging, live." /> },
    { name: "Rows that are not right", show: () => <Listed {...QUESTION_LIST} label="Questions with mistakes" hint="Press Save to see what is wrong." start={[...QUESTIONS, ["Which store?", "text", true], ["Q".repeat(126), "text", false]]} /> },
    { name: "The longest", show: () => <Listed {...VARIABLES} label="Long variables" start={LONG} /> },
    { name: "120 variables", show: () => <Listed {...VARIABLES} label="Many variables" start={many(120)} /> },
    { name: "The list is full", show: () => <Listed {...QUESTION_LIST} label="All questions" max={3} start={QUESTIONS} /> },
    { name: "More than it holds", show: () => <Listed {...QUESTION_LIST} label="Too many questions" max={2} start={QUESTIONS} /> },
    { name: "Nothing yet", show: () => <Listed {...VARIABLES} label="No variables" start={[]} /> },
    { name: "To read", show: () => <Listed {...QUESTION_LIST} label="Questions to read" start={[...QUESTIONS, [LONG_NAME, "text", true]]} readOnly="Only an administrator can change this." /> },
    { name: "Loading", show: () => <div className="w-full rounded-lg border bg-card p-3.5"><LoadingRows rows={5} /></div> },
    { name: "Did not load", show: () => <div className="w-full rounded-lg border bg-card p-3.5"><NotLoaded small what="The variables" still="Nothing was changed." onRetry={() => {}} /></div> },
  ],
};
