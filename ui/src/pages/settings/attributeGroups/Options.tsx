import { useRef, useState } from "react";
import { Archive, ArrowDown, ArrowUp, CornerDownRight, Pencil, Plus, Undo2, X } from "lucide-react";

import { SearchInput } from "@/components/patterns/SearchInput";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { useField } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { useFocusAfter } from "@/lib/boardFocus";
import { plain } from "@/lib/picker";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { MOST_OPTIONS, newOption, noneOffered, optionProblems, type OptionDraft } from "./optionDrafts";

const FIRST = 30;
const MORE = 50;

interface Props {
  options: OptionDraft[];
  /** What has an option: "item", "items". */
  nouns?: [string, string];
  onChange: (options: OptionDraft[]) => void;
}

const ITEMS: [string, string] = ["item", "items"];

/** The options of a choice, in the order people see them. */
export function Options({ options, nouns = ITEMS, onChange }: Props) {
  const box = useRef<HTMLDivElement>(null);
  const focus = useFocusAfter(box);
  const [text, setText] = useState("");
  const [limit, setLimit] = useState(FIRST);
  const [spelled, setSpelled] = useState<string[]>([]);
  const [merging, setMerging] = useState<OptionDraft | null>(null);
  const problems = optionProblems(options);
  const fits = options.filter((o) => !text.trim() || plain(`${o.label} ${o.also}`).includes(plain(text)));
  // One with a mistake is always drawn, so that Save can go to it.
  const drawn = options.filter((o) => fits.indexOf(o) >= 0 && fits.indexOf(o) < limit ? true : Boolean(problems[o.id]));
  const change = (id: string, part: Partial<OptionDraft>) => onChange(options.map((o) => (o.id === id ? { ...o, ...part } : o)));
  const move = (o: OptionDraft, by: number) => {
    const rest = options.filter((x) => x !== o);
    const to = options.indexOf(o) + by;
    onChange([...rest.slice(0, to), o, ...rest.slice(to)]);
  };
  const add = () => {
    const o = newOption();
    setText("");
    setLimit(Math.max(limit, options.length + 1));
    focus(`name:${o.id}`);
    onChange([...options, o]);
  };
  const last = options.length - 1;
  return (
    <div ref={box} role="group" aria-label="Options" className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <div className="grid gap-0.5">
        <span className="font-semibold">Options <span className="font-normal text-muted-foreground">{options.length} of {MOST_OPTIONS}</span></span>
        <span className="text-xs text-muted-foreground">Alternative spellings are recognized when someone enters or imports them.</span>
      </div>
      {options.length > FIRST && <SearchInput type="search" aria-label="Search options" placeholder="Search options" value={text} onChange={(e) => { setText(e.target.value); setLimit(FIRST); }} />}
      <ol className="grid grid-cols-[minmax(0,1fr)] gap-2">
        {drawn.map((o) => {
          const at = options.indexOf(o);
          const into = o.into && options.find((x) => x.key === o.into);
          if (into) return <Merged key={o.id} option={o} into={into} nouns={nouns} onUndo={() => change(o.id, { into: undefined })} />;
          return (
            <OptionRow
              key={o.id}
              option={o}
              at={at}
              problem={problems[o.id] ?? ""}
              spelled={spelled.includes(o.id)}
              onChange={(part) => change(o.id, part)}
              acts={{
                spell: () => { setSpelled([...spelled, o.id]); focus(`also:${o.id}`); },
                up: at === 0 ? undefined : () => move(o, -1),
                down: at === last ? undefined : () => move(o, 1),
                merge: options.some((x) => x.into === o.key && o.key) ? "Another option is being merged into it" : () => setMerging(o),
                remove: () => { focus("add"); onChange(options.filter((x) => x !== o)); },
              }}
            />
          );
        })}
      </ol>
      {text.trim() && fits.length === 0 && <p role="status" className="text-muted-foreground">No options match.</p>}
      {fits.length > limit && <div><Button type="button" variant="outline" onClick={() => setLimit(limit + MORE)}>Show {Math.min(MORE, fits.length - limit)} more</Button></div>}
      <Add none={noneOffered(options)} full={options.length >= MOST_OPTIONS} onAdd={add} />
      {merging && <Merge option={merging} options={options} onClose={() => { focus(`name:${merging.id}`); setMerging(null); }} onMerge={(into) => { change(merging.id, { into }); setMerging(null); }} />}
    </div>
  );
}

function Merged({ option: o, into, nouns, onUndo }: { option: OptionDraft; into: OptionDraft; nouns: [string, string]; onUndo: () => void }) {
  return (
    <li className="flex items-start justify-between gap-2 rounded-md border border-dashed p-2">
      <span className="grid min-w-0 wrap-anywhere"><b>{o.label}</b><span className="text-xs text-muted-foreground">Becomes “{into.label}” when you save{o.uses > 0 && `, on ${sayCount(o.uses)} ${nouns[o.uses === 1 ? 0 : 1]}`}</span></span>
      <Button type="button" variant="link" aria-label={`Undo merge of ${o.label}`} onClick={onUndo}>Undo</Button>
    </li>
  );
}

interface RowProps {
  option: OptionDraft;
  at: number;
  problem: string;
  /** Its other spellings are being changed. */
  spelled: boolean;
  onChange: (part: Partial<OptionDraft>) => void;
  acts: { spell: () => void; up?: () => void; down?: () => void; merge: (() => void) | string; remove: () => void };
}

const nothing = () => {};
const orWhy = (act: (() => void) | undefined, why: string) => (act ? { onSelect: act } : { reason: why, onSelect: nothing });

/** What can be done with an option. One that is saved is kept by what has it, so it is retired or merged. */
function menuOf(o: OptionDraft, acts: RowProps["acts"], onChange: RowProps["onChange"]): Action[][] {
  const merge: Action = { id: "merge", label: "Merge into another…", icon: CornerDownRight, ...(typeof acts.merge === "string" ? orWhy(undefined, acts.merge) : { onSelect: acts.merge }) };
  const retire: Action = o.retired ? { id: "back", label: "Use it again", icon: Undo2, onSelect: () => onChange({ retired: false }) } : { id: "retire", label: "Retire", icon: Archive, onSelect: () => onChange({ retired: true }) };
  return [
    [{ id: "also", label: "Alternative spellings…", icon: Pencil, onSelect: acts.spell }],
    [
      { id: "up", label: "Move up", icon: ArrowUp, ...orWhy(acts.up, "It is already first") },
      { id: "down", label: "Move down", icon: ArrowDown, ...orWhy(acts.down, "It is already last") },
    ],
    o.key ? [merge, retire] : [{ id: "remove", label: "Remove", icon: X, onSelect: acts.remove }],
  ];
}

const sayUses = (o: OptionDraft) => [o.retired && "Retired.", o.uses > 0 && `Used ${o.uses === 1 ? "once" : `${sayCount(o.uses)} times`}`].filter(Boolean).join(" ");

function OptionRow({ option: o, at, problem, spelled, onChange, acts }: RowProps) {
  const name = o.label.trim() || `option ${at + 1}`;
  const { message, control, leave } = useField({ label: `Option ${at + 1}`, blank: false, missing: "", check: () => problem });
  const says = sayUses(o);
  return (
    <li className={cn("grid grid-cols-[minmax(0,1fr)_auto] gap-x-1.5 gap-y-1", o.retired && "text-muted-foreground")}>
      <div className="grid gap-1">
        <Input {...control} data-focus={`name:${o.id}`} aria-label={`Option ${at + 1}`} aria-describedby={`${control.id}-error`} placeholder="Name" autoComplete="off" value={o.label} onChange={(e) => onChange({ label: e.target.value })} onBlur={leave} />
        <Spellings option={o} name={name} open={spelled || (message !== "" && o.also !== "")} onChange={(also) => onChange({ also })} />
        {says && <span className="text-xs text-muted-foreground">{says}</span>}
        <span id={`${control.id}-error`} role="alert" className="text-xs text-destructive empty:hidden">{message}</span>
      </div>
      <ActionMenu label={`More actions for ${name}`} groups={menuOf(o, acts, onChange)} />
    </li>
  );
}

function Spellings({ option: o, name, open, onChange }: { option: OptionDraft; name: string; open: boolean; onChange: (also: string) => void }) {
  if (open) return <Input data-focus={`also:${o.id}`} aria-label={`Alternative spellings of ${name}, separated by commas`} placeholder="Alternative spellings, separated by commas" autoComplete="off" value={o.also} onChange={(e) => onChange(e.target.value)} />;
  return o.also ? <span className="text-xs text-muted-foreground wrap-anywhere">Also: {o.also}</span> : null;
}

function Add({ none, full, onAdd }: { none: boolean; full: boolean; onAdd: () => void }) {
  const { message, control } = useField({ label: "Options", blank: false, missing: "", check: () => (none ? "Add at least one option." : "") });
  return (
    <div className="grid justify-items-start gap-1">
      {message && <span id={`${control.id}-error`} role="alert" className="text-xs text-destructive">{message}</span>}
      <Button type="button" variant="outline" id={control.id} data-focus="add" reason={full ? `A choice can have up to ${MOST_OPTIONS} options` : undefined} onClick={onAdd}><Plus aria-hidden />Add option</Button>
    </div>
  );
}

/** Which option another one becomes. Only one that is saved: what has the old one is changed with this save. */
function Merge({ option, options, onClose, onMerge }: { option: OptionDraft; options: OptionDraft[]; onClose: () => void; onMerge: (key: string) => void }) {
  const [into, setInto] = useState<string | null>(null);
  const others = options.filter((o) => o.key && o !== option && !o.retired && !o.into).map((o) => ({ id: o.key!, name: o.label, words: o.also }));
  return (
    <Sheet open kind="small" onClose={onClose} title={`Merge ${option.label} into another option`} dirty={false} onSubmit={() => into && onMerge(into)} footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">Merge</Button></>}>
      <PickOneField label="Merge into" required missing="Choose an option." help="The options are merged when you save." source={{ word: ["option", "options"], placeholder: "Search options", items: others, whenEmpty: "Save another option first." }} value={into} onChange={setInto} />
    </Sheet>
  );
}
