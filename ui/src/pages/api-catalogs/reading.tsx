import * as React from "react";
import { CircleCheck } from "lucide-react";

import { useReadDescription, type DescriptionSource, type ReadDescription } from "@/api/admin/hooks/apiCatalogs";
import { refusedField } from "@/api/changes";
import { Card } from "@/components/ui/card";
import { RadioField } from "@/components/ui/choice-field";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { UploadField } from "@/components/ui/upload-field";
import type { Picked } from "@/lib/upload";
import { plural } from "@/lib/values";
import { checkAddress } from "./words";

// Where an API description is, and what the portal finds in it before
// anything is saved (#3457, #3458).

export type How = "url" | "file" | "text" | "later";

export interface Where {
  how: How;
  url: string;
  file: Picked | null;
  text: string;
}

const NOWHERE: Where = { how: "url", url: "", file: null, text: "" };
const VALUE: Record<How, (w: Where) => unknown> = { url: (w) => w.url.trim(), file: (w) => w.file?.file, text: (w) => w.text, later: () => "" };
const same = (a: Where, b: Where) => a.how === b.how && VALUE[a.how](a) === VALUE[b.how](b);

async function sourceOf(where: Where): Promise<DescriptionSource> {
  if (where.how === "url") return { url: where.url.trim() };
  if (where.how === "file") return { content: (await where.file?.file?.text()) ?? "", file: true };
  return { content: where.text };
}

export interface Found {
  told: ReadDescription;
  source: DescriptionSource;
}

/** Where a description is and what was read there. `against` names the one in use, to compare with. */
export function useReading(against: { catalog?: string; spec?: string } = {}) {
  const [where, setWhere] = React.useState(NOWHERE);
  const [read, setRead] = React.useState<(Found & { of: Where }) | null>(null);
  const [refused, setRefused] = React.useState("");
  const ask = useReadDescription();
  const change = (next: Where) => {
    setWhere(next);
    setRefused("");
    ask.reset();
  };
  const start = async (then?: (told: ReadDescription) => void) => {
    const source = await sourceOf(where);
    ask.mutate({ ...source, ...against }, {
      onSuccess: (told) => {
        setRead({ of: where, told, source });
        then?.(told);
      },
    });
  };
  const about = refusedField(ask.error);
  const inField = about === "url" || about === "content";
  return {
    where,
    change,
    start,
    found: read && same(read.of, where) ? read : null,
    reading: ask.isPending,
    /** What is wrong with the address, the file or the text. */
    error: refused || (inField ? ask.error?.message : undefined),
    /** Says at the address, the file or the text why it cannot be used. */
    refuse: setRefused,
    failure: ask.error && !inField ? `The description was not read: ${ask.error.message}` : undefined,
    typed: !same(where, NOWHERE),
  };
}

export type Reading = ReturnType<typeof useReading>;

const HOWS: { value: How; label: string; help?: string }[] = [
  { value: "url", label: "At a web address", help: "The portal can look there for changes." },
  { value: "file", label: "In a file", help: "OpenAPI, Swagger, WSDL or GraphQL, up to 10 MB." },
  { value: "text", label: "I paste the text" },
  { value: "later", label: "I add it later", help: "Connections with this catalog offer no operations until then." },
];

/** Asks where the description is, and shows what was found there. */
export function WhereFields({ reading, later = false }: { reading: Reading; later?: boolean }) {
  const { where, change, error, found } = reading;
  return (
    <>
      <RadioField label="Where is the description of the API?" value={where.how} onChange={(how) => change({ ...where, how })} options={later ? HOWS : HOWS.slice(0, 3)} />
      {where.how === "url" && <TextField label="Web address" required missing="Type the address." max={2000} example="https://api.example.com/openapi.yaml" help="The portal must be able to open it without signing in." value={where.url} onChange={(url) => change({ ...where, url })} check={checkAddress} error={error} />}
      {where.how === "file" && <UploadField label="File" required rules={{ maxSize: 10 * 1024 * 1024 }} value={where.file} onChange={(file) => change({ ...where, file })} error={error} />}
      {where.how === "text" && <TextAreaField label="Text of the description" required code rows={8} missing="Paste the text." help="Up to 10 MB. The portal finds out by itself which format it is." value={where.text} onChange={(text) => change({ ...where, text })} error={error} />}
      {reading.reading && <p role="status" className="text-muted-foreground">Reading the description…</p>}
      {found && <WhatWasFound told={found.told} />}
    </>
  );
}

function WhatWasFound({ told }: { told: ReadDescription }) {
  const title = React.useRef<HTMLElement>(null);
  React.useEffect(() => title.current?.focus(), []);
  return (
    <Card role="status" className="grid gap-1 px-3.5 py-3">
      <span className="flex min-w-0 items-start gap-2 text-ok">
        <CircleCheck aria-hidden className="mt-0.5 size-4 shrink-0" />
        <b ref={title} tabIndex={-1} className="min-w-0 outline-none wrap-anywhere">{told.title}{told.version && `, version ${told.version}`}</b>
      </span>
      <span className="text-muted-foreground">{told.format}, {plural(told.operations, "operation")}</span>
      {told.example && <span className="text-muted-foreground wrap-anywhere">For example, {told.example.method} <code className="font-mono text-code">{told.example.url ?? told.example.path}</code></span>}
    </Card>
  );
}

/** What the button of a form does next: read the description, or save. */
export const nextStep = (reading: Reading, save: string) => (reading.where.how === "later" || reading.found ? save : "Read the description");
export const isRead = (reading: Reading) => reading.where.how === "later" || reading.found !== null;
