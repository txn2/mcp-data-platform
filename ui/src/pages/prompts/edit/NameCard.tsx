import { useState } from "react";

import { useNameFree } from "@/api/prompts/prompts";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { useDebounced } from "@/lib/useDebounced";
import { codeProblem } from "./draft";
import type { About, PromptWriting } from "./usePromptWriting";

const Code = ({ children }: { children: string }) => <code className="font-mono text-code wrap-anywhere">{children}</code>;

const TAKEN = "There is a prompt with this name. Choose another one.";

/** Whether assistants can use the name, asked while it is typed. */
function useCode({ value, code }: PromptWriting, { saved, admin }: About) {
  const wrong = code && codeProblem(code);
  const asked = useDebounced(wrong || code === saved?.name ? "" : code, 250);
  const place = admin ? { scope: value.scope, owner: value.owner } : {};
  const { data } = useNameFree({ name: asked, id: saved?.id, admin, ...place });
  const known = asked === code ? data : undefined;
  return { free: known?.available === true, problem: wrong || whyTaken(known) };
}

const whyTaken = (answer?: { available: boolean; reason?: string }) => (answer && !answer.available ? (answer.reason ?? TAKEN) : "");

/** What people and assistants call the prompt, and what it is for. */
export function NameCard({ about, writing }: { about: About; writing: PromptWriting }) {
  const { value, change, refused } = writing;
  const code = useCode(writing, about);
  const [open, setOpen] = useState(false);
  const old = about.saved?.name ?? null;
  const chosen = open || value.code !== old;
  const choose = (on: boolean) => {
    setOpen(on);
    change({ code: on ? writing.code : old });
  };
  // While the name for assistants follows the title, the title is what has to change.
  const check = (title: string) => (value.code !== null ? "" : writing.code ? code.problem : title.trim() && "Use at least one letter or number.");
  return (
    <SectionCard title="Name and description">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
        <div className="grid gap-1.5">
          <TextField label="Name" required max={200} example="Weekly sales summary" missing="Type a name." value={value.title} onChange={(title) => change({ title })} check={check} error={refused("display_name")} />
          {!chosen && <Made {...{ about, writing, code }} onChoose={() => choose(true)} />}
        </div>
        {chosen && <Chosen {...{ about, writing, problem: code.problem }} onLeave={() => choose(false)} />}
        <TextAreaField label="Description" rows={3} max={1000} help="Assistants choose a prompt by this text. Say what it does and when to use it." value={value.description} onChange={(description) => change({ description })} error={refused("description")} />
      </div>
    </SectionCard>
  );
}

function sayMade({ about, writing, code }: { about: About; writing: PromptWriting; code: { free: boolean } }) {
  if (!writing.code) return "The name for assistants is made from it.";
  return <>Assistants call it <Code>{writing.code}</Code>.{!about.saved && code.free && " This name is free."}</>;
}

function Made({ onChoose, ...props }: { about: About; writing: PromptWriting; code: { free: boolean }; onChoose: () => void }) {
  return (
    <p className="text-muted-foreground">
      <span role="status">{sayMade(props)}</span>
      <Button type="button" variant="link" className="px-1" aria-label="Change the name for assistants" onClick={onChoose}>Change…</Button>
    </p>
  );
}

function Chosen({ about: { saved }, writing, problem, onLeave }: { about: About; writing: PromptWriting; problem: string; onLeave: () => void }) {
  const { value, change, refused } = writing;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <TextField code label="Name for assistants" required missing="Type a name." help="Small letters, numbers, - and _. Up to 128 characters." value={value.code ?? ""} onChange={(code) => change({ code })} check={() => problem} error={refused("name")} />
      {saved && value.code && value.code !== saved.name && <Note tone="warn">Chats and notes that use the old name <Code>{saved.name}</Code> no longer find this prompt.</Note>}
      <Button type="button" variant="link" className="justify-self-start px-0" onClick={onLeave}>{saved ? "Keep the old name" : "Make it from the name"}</Button>
    </div>
  );
}
