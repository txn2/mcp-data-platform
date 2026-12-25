import { useState } from "react";
import { X } from "lucide-react";

import type { Param } from "@/api/automations/one";
import { Button } from "@/components/ui/button";
import { Field, boxClass, useField } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Note } from "@/components/ui/say";
import { afterPress } from "@/lib/afterPress";
import { parseNumber, showNumber } from "@/lib/quantity";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { fits, nameOf, sayAllowed } from "./values";

// Several values under one name: one at a time, or many pasted lines.

const SHOWN = 24;
const isNumber = (p: Param) => p.items === "int" || p.items === "float";
const cut = (text: string, n: number) => ([...text].length > n ? `${[...text].slice(0, n - 1).join("")}…` : text);

function wrongNumber(p: Param, value: unknown): string {
  const n = typeof value === "number" ? value : NaN;
  if (Number.isNaN(n)) return "is not a number";
  if (p.items === "int" && n % 1 !== 0) return "is not a whole number";
  const limits = sayAllowed(p.min, p.max, (v) => showNumber(Number(v)));
  const out = (p.min !== undefined && n < Number(p.min)) || (p.max !== undefined && n > Number(p.max));
  return out ? `is not ${limits.charAt(0).toLowerCase()}${limits.slice(1, -1)}` : "";
}

/** What is wrong with one value, or "". */
export function wrongEntry(p: Param, value: unknown): string {
  if (isNumber(p)) return wrongNumber(p, value);
  if (p.items === "date") return /^\d{4}-\d\d-\d\d$/.test(String(value)) ? "" : "is not a day such as 2026-12-21";
  return fits(p.pattern, String(value)) ? "" : "does not have the right form";
}

function problemOf(p: Param, list: unknown[]): string {
  const wrong = list.filter((v) => wrongEntry(p, v));
  if (wrong.length === 1) return `“${cut(String(wrong[0]), 60)}” ${wrongEntry(p, wrong[0])}. ${p.pattern_help ?? ""}`.trim();
  if (wrong.length > 1) return `${sayCount(wrong.length)} values are wrong. ${p.pattern_help ?? ""}`.trim();
  if (p.max_items !== undefined && list.length > p.max_items) return `${sayCount(list.length)} values are too many. The most is ${sayCount(p.max_items)}.`;
  return p.min_items !== undefined && list.length < p.min_items ? `Add at least ${plural(p.min_items, "value")}.` : "";
}

/** The wrong ones first, so that they are never behind "Show all". */
function shownOf(p: Param, list: unknown[], all: boolean) {
  const entries = list.map((value, i) => ({ value, i, wrong: wrongEntry(p, value) !== "" }));
  return all ? entries : [...entries.filter((e) => e.wrong), ...entries.filter((e) => !e.wrong)].slice(0, SHOWN);
}

const helpOf = (p: Param) => [p.description, p.pattern_help ?? (isNumber(p) ? sayAllowed(p.min, p.max, (v) => showNumber(Number(v))) : ""), p.max_items && `Up to ${plural(p.max_items, "value")}.`].filter(Boolean).join(" ");

interface Props {
  param: Param;
  value: unknown[];
  onChange: (value: unknown[]) => void;
  error?: string;
}

function Chips({ param, value, onChange }: Omit<Props, "error">) {
  const [all, setAll] = useState(false);
  const wrong = value.filter((v) => wrongEntry(param, v)).length;
  const clear = (next: unknown[]) => {
    const was = value;
    onChange(next);
    toast({ text: `${plural(was.length - next.length, "value")} removed`, undo: () => onChange(was) });
  };
  if (value.length === 0) return <p className="text-xs text-muted-foreground">No value yet. You can paste many at once, one on each line.</p>;
  return (
    <>
      <ul aria-label={`Values of ${nameOf(param)}`} className="flex flex-wrap gap-1.5">
        {shownOf(param, value, all).map((e) => (
          <li key={e.i} className={cn("flex max-w-full items-center rounded-md border bg-muted pl-2", e.wrong && "border-destructive text-destructive")}>
            <span className="min-w-0 wrap-anywhere">{cut(String(e.value), 80)}</span>
            <Button type="button" variant="ghost" size="icon" aria-label={`Remove ${cut(String(e.value), 60)}`} onClick={() => onChange(value.filter((_, i) => i !== e.i))}><X aria-hidden /></Button>
          </li>
        ))}
      </ul>
      <div className="flex flex-wrap items-center gap-x-3 text-xs text-muted-foreground">
        <span>{plural(value.length, "value")}{wrong > 0 && `, ${sayCount(wrong)} wrong`}</span>
        {value.length > SHOWN && <Button type="button" variant="link" className="px-0" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(value.length)}`}</Button>}
        {wrong > 0 && <Button type="button" variant="link" className="px-0" onClick={() => clear(value.filter((v) => !wrongEntry(param, v)))}>Remove the {wrong === 1 ? "wrong one" : `${sayCount(wrong)} wrong ones`}</Button>}
        {value.length > 4 && <Button type="button" variant="link" className="px-0" onClick={() => clear([])}>Remove all</Button>}
      </div>
    </>
  );
}

export function ListOfValues({ param, value, onChange, error }: Props) {
  const [text, setText] = useState("");
  const [comma, setComma] = useState<string[]>([]);
  const { id, message, control } = useField({
    label: nameOf(param),
    required: param.required,
    error,
    blank: value.length === 0 && text.trim() === "",
    missing: "Add at least one value.",
    check: () => (text.trim() ? `“${cut(text.trim(), 60)}” is not in the list yet. Add it, or clear the field.` : problemOf(param, value)),
  });
  const read = (line: string): unknown => (isNumber(param) && !Number.isNaN(parseNumber(line)) ? parseNumber(line) : line);
  const add = (lines: string[], from = value) => {
    const typed = lines.map((l) => l.trim()).filter(Boolean);
    const fresh = [...new Set(typed.map(read))].filter((v) => !from.includes(v));
    onChange([...from, ...fresh]);
    setText("");
    setComma(typed.length === 1 && typeof fresh[0] === "string" && /[,;\t]/.test(fresh[0]) ? fresh[0].split(/[,;\t]/).map((x) => x.trim()).filter(Boolean) : []);
    const twice = typed.length - fresh.length;
    if (typed.length > 1 || twice > 0) toast({ text: `${plural(fresh.length, "value")} added${twice > 0 ? `. ${twice === 1 ? "1 was" : `${sayCount(twice)} were`} already in the list` : ""}` });
  };
  return (
    <Field id={id} label={nameOf(param)} required={param.required} help={helpOf(param)} message={message}>
      <div className="flex gap-2">
        <Input
          {...control}
          className={boxClass}
          value={text}
          autoComplete="off"
          inputMode={isNumber(param) ? "decimal" : undefined}
          onChange={(e) => setText(e.target.value)}
          onBlur={() => afterPress(() => { if (text.trim()) add([text]); })}
          onKeyDown={(e) => {
            if (e.key !== "Enter" || !text.trim()) return;
            e.preventDefault();
            add([text]);
          }}
          onPaste={(e) => {
            const lines = e.clipboardData.getData("text").split(/\r?\n/);
            if (lines.filter((l) => l.trim()).length < 2) return;
            e.preventDefault();
            add([text, ...lines]);
          }}
        />
        <Button type="button" variant="outline" onClick={() => add([text])}>Add</Button>
      </div>
      {comma.length > 1 && (
        <Note>
          One value with {comma.length === 2 ? "a comma" : "commas"} was added.{" "}
          <Button type="button" variant="link" className="px-0" onClick={() => add(comma, value.slice(0, -1))}>Make {sayCount(comma.length)} values of it</Button>
        </Note>
      )}
      <Chips param={param} value={value} onChange={onChange} />
    </Field>
  );
}
