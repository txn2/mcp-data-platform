import { useState, type RefObject } from "react";
import { Pencil, Search, X } from "lucide-react";

import type { EditorHold } from "@/components/MarkdownEditor";
import { SectionCard } from "@/components/patterns/SectionCard";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { TextField } from "@/components/ui/text-field";
import { toast } from "@/lib/toast";
import { useLatest } from "@/lib/useLatest";
import { sayCount } from "@/lib/values";
import { quoted } from "../parts/words";
import { namesOf } from "./draft";
import type { PromptWriting } from "./usePromptWriting";
import { placeOf, putBack, swapValue } from "./values";
import { RenameSheet } from "./ValueSheets";

const FEW = 8;
const NEW = { description: "", required: true };

/** The values that the text asks for, found while it is typed. */
export function ValuesCard({ writing, editor }: { writing: PromptWriting; editor: RefObject<EditorHold | null> }) {
  const { value, change } = writing;
  const [all, setAll] = useState(false);
  const [renaming, setRenaming] = useState<string | null>(null);
  const now = useLatest(writing);
  const names = namesOf(value);
  const helpOf = (name: string) => value.helps[name] ?? NEW;
  const takeOut = (name: string) => {
    const before = value.text;
    change({ text: swapValue(before, name, "") });
    toast({ text: `${quoted(name)} was removed from the text`, undo: () => now.current.change({ text: putBack(before, name, now.current.value.text) }) });
  };
  const rename = (name: string, to: string) => change({ text: swapValue(value.text, name, to), helps: { ...value.helps, [to]: helpOf(name) } });
  return (
    <SectionCard title={<>Input values {names.length > 0 && <span className="font-normal text-muted-foreground">{sayCount(names.length)}</span>}</>}>
      {names.length === 0 ? <p className="text-muted-foreground">No input values. Insert a value for text that changes with each run.</p> : (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
          <ul aria-label="Input values" className="grid grid-cols-[minmax(0,1fr)]">
            {(all ? names : names.slice(0, FEW)).map((name) => (
              <Value key={name} name={name} help={helpOf(name)} onHelp={(help) => change({ helps: { ...value.helps, [name]: { ...helpOf(name), ...help } } })} onRename={() => setRenaming(name)} onShow={() => editor.current?.show(placeOf(name))} onOut={() => takeOut(name)} />
            ))}
          </ul>
          {names.length > FEW && <Button type="button" variant="link" className="justify-self-start px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${names.length} values`}</Button>}
          <p className="text-muted-foreground">The assistant asks for required values that are missing.</p>
        </div>
      )}
      {renaming && <RenameSheet name={renaming} known={names} onClose={() => setRenaming(null)} onRename={(to) => rename(renaming, to)} />}
    </SectionCard>
  );
}

interface ValueProps {
  name: string;
  help: { description: string; required: boolean };
  onHelp: (help: Partial<{ description: string; required: boolean }>) => void;
  onRename: () => void;
  onShow: () => void;
  onOut: () => void;
}

const Value = ({ name, help, onHelp, onRename, onShow, onOut }: ValueProps) => (
  <li>
    <div role="group" aria-label={name} className="grid grid-cols-[minmax(0,1fr)] gap-1 border-b py-2.5">
      <div className="flex items-center gap-3">
        <b className="min-w-0 flex-1 font-mono text-code wrap-anywhere">{name}</b>
        <CheckField label="Required" value={help.required} onChange={(required) => onHelp({ required })} />
        <ActionMenu label={`More actions for ${name}`} groups={[[{ id: "rename", label: "Rename…", icon: Pencil, onSelect: onRename }, { id: "show", label: "Show in text", icon: Search, onSelect: onShow }]]} destructive={[{ id: "out", label: "Remove from text", icon: X, onSelect: onOut }]} />
      </div>
      <TextField label="Description" max={500} example="Name of the district" value={help.description} onChange={(description) => onHelp({ description })} />
    </div>
  </li>
);
