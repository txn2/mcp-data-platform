import { useState } from "react";
import { KeyRound } from "lucide-react";

import type { VariableValue } from "@/api/applications/variables";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { readValue, type Line } from "./valueParts";

const LONG = 200;

function LongText({ text, children }: { text: string; children: React.ReactNode }) {
  const [whole, setWhole] = useState(false);
  const long = text.length > LONG;
  return (
    <span className="min-w-0">
      <span className="whitespace-pre-wrap wrap-anywhere">{long && !whole ? `${text.slice(0, LONG)}…` : text}</span> {children}
      {long && <Button type="button" variant="link" size="xs" className="px-1" aria-expanded={whole} onClick={() => setWhole(!whole)}>{whole ? "Show less" : "Show all"}</Button>}
    </span>
  );
}

function Value({ value }: { value?: VariableValue }) {
  if (!value) return <Badge variant="outline" className="justify-self-start text-warn">Not set</Badge>;
  const { secret, text = "" } = readValue(value.value);
  const gone = (value.secrets ?? []).some((s) => !s.exists) && <Badge variant="destructive">Deleted</Badge>;
  if (secret) return <span className="flex flex-wrap items-center gap-1.5"><KeyRound aria-hidden className="size-4 shrink-0 text-muted-foreground" /><span className="min-w-0 wrap-anywhere">Secret {secret}</span>{gone}</span>;
  if (text === "") return <span className="text-muted-foreground">Empty text</span>;
  return <LongText text={text}>{gone}</LongText>;
}

/** What each environment gets. */
export function VariableValues({ lines, several }: { lines: Line[]; several: boolean }) {
  return (
    <ul className="grid grid-cols-[minmax(0,1fr)] gap-1">
      {lines.map((l) => (
        <li key={l.environments.join()} className="grid grid-cols-[minmax(0,8rem)_minmax(0,1fr)] gap-x-3 max-md:grid-cols-[minmax(0,1fr)]">
          {several && <span className="text-muted-foreground wrap-anywhere">{l.environments.join(", ") || "All environments"}</span>}
          <Value value={l.value} />
        </li>
      ))}
    </ul>
  );
}
