import type { ReactNode } from "react";

import { SectionCard } from "@/components/patterns/SectionCard";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import type { FieldProps } from "@/components/ui/field";
import type { PickItem, PickSource } from "@/lib/picker";
import { useSourceEditor } from "./context";
import { USUAL, USUAL_DATABASE, USUAL_MAILBOX } from "./draft";
import { databaseExample } from "./example";
import { pathsIn, readPath, sayPath, sayValue, valueAt } from "./paths";

/** One card of the form. */
export const Card = ({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) => (
  <SectionCard title={title} action={action}><div className="grid grid-cols-[minmax(0,1fr)] gap-5">{children}</div></SectionCard>
);

export const Code = ({ children }: { children: ReactNode }) => <code className="font-mono text-code wrap-anywhere">{children}</code>;

const PARTS = { config: USUAL, imap: USUAL_MAILBOX, postgres: USUAL_DATABASE };
type Parts = typeof PARTS;

/**
 * One number of the settings. The usual one is shown where none is set, and is
 * left out again when somebody goes back to it. `per` is how many of the
 * field's units are one of the server's.
 */
export function useNumbers() {
  const editor = useSourceEditor();
  const of = (draft: typeof editor.draft, part: keyof Parts) => (part === "config" ? draft.config : draft.config[part]) as Record<string, number | null | undefined> | undefined;
  return <P extends keyof Parts>(part: P, k: string & keyof Parts[P], per = 1) => {
    const usual = PARTS[part][k] as number;
    const was = of(editor.start, part)?.[k];
    const now = of(editor.draft, part)?.[k];
    const shown = now === undefined ? usual : now;
    return {
      value: shown === null ? null : shown * per,
      onChange: (next: number | null) => {
        const value = next === null ? null : next / per;
        (editor[part] as (change: object) => void)({ [k]: value === (was ?? usual) ? was : value });
      },
    };
  };
}

type Lines = Omit<FieldProps, "required"> & { word: [string, string]; example: string; missing: string; value: string[]; onChange: (value: string[]) => void; wrong: (text: string) => string; items?: PickItem[]; max?: number };

/** Several values that somebody types, or chooses where the portal has found some. */
export function LinesField({ word, example, value, onChange, wrong, items, ...field }: Lines) {
  const make = (text: string): PickItem | null => (wrong(text.trim()) ? null : { id: text.trim(), name: text.trim() });
  return (
    <PickManyField
      {...field} required value={value} onChange={onChange} known={value.map((v) => ({ id: v, name: v }))}
      source={{ word, placeholder: items ? `Search ${word[1]}` : `Type a ${word[0]}, such as ${example}`, items: items ?? [], accept: make, whenEmpty: `Type the ${word[0]} and press Enter.` }}
    />
  );
}

interface PathProps extends FieldProps {
  value: string | null | undefined;
  onChange: (path: string | undefined) => void;
  missing?: string;
  /** Lists are chosen here, and not fields. */
  list?: boolean;
  /** Looks into an entry of the list, once one is chosen. */
  inEntry?: boolean;
  /** [*] may stand for every entry of a list. */
  star?: boolean;
}

/** What the fields are chosen from: the example, or one entry of its list. */
function useLookedAt(inEntry: boolean): unknown {
  const { example, draft } = useSourceEditor();
  if (!example?.body) return undefined;
  const { split } = draft.config;
  if (!inEntry || typeof split !== "string") return example.body;
  const list = split ? valueAt(example.body, split) : undefined;
  return Array.isArray(list) ? list[0] : undefined;
}

const WHOLE = { id: "$", name: "The whole body" };

const WORDS: Record<"list" | "field", [string, string]> = { list: ["list", "lists"], field: ["field", "fields"] };

/** The fields of the example, or the lists in it, to choose from. */
function offered(looked: unknown, list: boolean): PickItem[] {
  const found = looked === undefined ? [] : pathsIn(looked).filter((p) => p.list === list && p.path !== "$").map((p) => ({ id: p.path, name: sayPath(p.path), detail: sayValue(p.value) }));
  return list ? [{ ...WHOLE, detail: Array.isArray(looked) ? sayValue(looked) : "When the body itself is a list" }, ...found] : found;
}

/** A place in the body: chosen from the example, or typed as order.id. */
export function PathField({ value, onChange, list = false, inEntry = false, star = false, ...field }: PathProps) {
  const looked = useLookedAt(inEntry);
  const items = offered(looked, list);
  const chosen = value ? readPath(value, true) || value : null;
  const known = chosen === null ? [] : [items.find((f) => f.id === chosen) ?? { id: chosen, name: sayPath(chosen), detail: looked === undefined ? undefined : "Not in the example" }];
  const accept = (text: string): PickItem | null => {
    const path = readPath(text, star);
    return path && (list || path !== "$") ? { id: path, name: sayPath(path), detail: "Typed" } : null;
  };
  const source: PickSource = {
    word: WORDS[list ? "list" : "field"], placeholder: "Choose one, or type a path such as order.id", items, accept,
    whenEmpty: "Type where it is in the body, such as order.id or items[0].id.", hint: "You can also type a path, such as items[0].id",
  };
  return <PickOneField {...field} source={source} known={known} value={chosen} onChange={(path) => onChange(path ?? undefined)} />;
}

/** What an event of this source holds, for one of a database that never sent any. */
export const exampleOfDatabase = (mode: "notify" | "outbox" | null | undefined) => ({ headers: [], body: databaseExample(mode) });
