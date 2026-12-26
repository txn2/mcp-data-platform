import type { ComponentProps, ReactNode } from "react";

import { changedSince } from "@/api/changes";
import { usePrompt } from "@/api/prompts/prompts";
import type { PromptRow, PromptValue } from "@/api/prompts/types";
import { Loading, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { Told } from "../page/TextCard";
import { NewerText, otherText, useRead } from "./NewerText";

// The text of a prompt, read before it is approved (#3451).

export const Part = ({ title, children }: { title: string; children: ReactNode }) => <section className="grid grid-cols-[minmax(0,1fr)] gap-1.5"><h3 className="font-semibold">{title}</h3>{children}</section>;

export function Values({ values }: { values: PromptValue[] }) {
  if (values.length === 0) return null;
  return (
    <Part title="Values it asks for">
      <ul className="grid grid-cols-[minmax(0,1fr)]">
        {values.map((v) => <li key={v.name} className="flex justify-between gap-3 border-b py-1.5 last:border-b-0"><span className="grid min-w-0"><b className="font-mono text-code wrap-anywhere">{v.name}</b>{v.description && <span className="text-muted-foreground wrap-anywhere">{v.description}</span>}</span><span className="shrink-0 text-muted-foreground">{v.required ? "Needed" : "Optional"}</span></li>)}
      </ul>
    </Part>
  );
}

/** The one prompt that a sheet is about, held as it was read. A text that somebody saves meanwhile stands aside as `newer`. */
export function useReading(row: PromptRow | undefined) {
  const read = usePrompt(row?.id ?? "", true, row !== undefined);
  return { ...useRead(read.data, otherText), failed: read.isError, retry: () => void read.refetch() };
}

export type Reading = ReturnType<typeof useReading>;

/** The version of each prompt that the person had in front of them, so that no other text is approved. */
export const versionsRead = (rows: PromptRow[], { prompt }: Reading) =>
  Object.fromEntries(rows.map((r) => [r.id, prompt?.id === r.id ? prompt.base_version : r.base_version]));

/** The text that is about to be approved, and the values it asks for. */
export function ToRead({ reading: { prompt, failed, retry } }: { reading: Reading }) {
  if (!prompt) return failed ? <NotLoaded small what="The text" onRetry={retry} /> : <Loading />;
  return (
    <>
      <Part title="What the assistant is told"><Told text={prompt.content} values={prompt.arguments} /></Part>
      <Values values={prompt.arguments} />
    </>
  );
}

type Again = Omit<ComponentProps<typeof Sheet>, "children"> & { reading: Reading; error: Error | null; onGoOn: () => void };

/** Stands in place of a sheet when its text was changed meanwhile: what is new is read before anything can be decided again. */
export function ReadAgain({ reading: { prompt, newer, goOn }, error, onGoOn, ...sheet }: Again) {
  if (!prompt || !newer) return null;
  return <Sheet {...sheet}><NewerText about="prompt" before={prompt} now={newer} since={changedSince(error)} onGoOn={() => { onGoOn(); goOn(); }} /></Sheet>;
}
