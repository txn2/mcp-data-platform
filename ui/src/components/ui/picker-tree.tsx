import * as React from "react";
import { ChevronRight } from "lucide-react";

import { foundIn, openAtFirst, pathText, type TreeChoice } from "@/lib/pickerTree";
import { pathOf, rowsOf } from "@/lib/treeOrder";
import { cn } from "@/lib/utils";
import { IconButton } from "./button";
import { Marked } from "./picker-item";

interface Props {
  /** The heading above the whole tree: "All projects". */
  title: string;
  items: TreeChoice[];
  /** Some are chosen with boxes, one with dots. */
  many?: boolean;
  chosen: ReadonlySet<string>;
  /** So for some of what is being changed, not all. */
  part?: ReadonlySet<string>;
  onChange: (id: string, on: boolean) => void;
  /** Nothing can be changed now. */
  disabled?: boolean;
  /** What is looked for. */
  text?: string;
  /** What to say, and offer, when nothing has it. */
  whenNone?: React.ReactNode;
  /** The ones most likely wanted, above the tree. They are in it too. */
  first?: { title: string; ids: string[] };
  /** The dot that chooses none of them: "None (top level)". */
  none?: string;
}

const BOX = "mt-0.5 size-4 shrink-0 cursor-pointer accent-primary outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring disabled:cursor-default";
const DEEPEST = 4;

interface RowProps extends Pick<Props, "many" | "chosen" | "part" | "onChange" | "disabled"> {
  item: TreeChoice;
  /** The names above it, for a row outside the tree. */
  path?: string;
  text?: string;
  name: string;
  /** Said once, by the first of the two rows it may have. */
  alert?: boolean;
}

const detailOf = (item: TreeChoice, path?: string) => [path && `In ${path}`, item.reason, item.note].filter(Boolean).join(" · ");

function Row({ item, path, text = "", name, alert = true, many, chosen, part, onChange, disabled }: RowProps) {
  const on = chosen.has(item.id);
  const some = !on && part?.has(item.id) === true;
  const id = React.useId();
  return (
    <label className="flex min-h-11 min-w-0 flex-1 cursor-pointer items-start gap-2.5 py-2 has-disabled:cursor-default md:min-h-0 md:py-1">
      <input
        type={many ? "checkbox" : "radio"}
        name={many ? undefined : name}
        data-choice={item.id}
        className={BOX}
        checked={on}
        ref={(el) => { if (el) el.indeterminate = some; }}
        disabled={disabled || item.reason !== undefined}
        aria-labelledby={`${id}-name`}
        aria-describedby={`${id}-detail`}
        onChange={(e) => onChange(item.id, e.target.checked)}
      />
      <span className="min-w-0 flex-1 wrap-anywhere">
        <span id={`${id}-name`} className="block"><Marked text={item.title} typed={text} /></span>
        <span id={`${id}-detail`} className="block text-xs text-muted-foreground">
          {detailOf(item, path)}
          {item.error && <span role={alert ? "alert" : undefined} className="block text-destructive">{item.error}</span>}
        </span>
      </span>
    </label>
  );
}

function Fold({ item, open, onFold }: { item: TreeChoice; open: boolean; onFold: () => void }) {
  return (
    <IconButton type="button" variant="ghost" size="icon-sm" className="shrink-0" label={`${open ? "Collapse" : "Expand"} ${item.title}`} aria-expanded={open} onClick={onFold}>
      <ChevronRight aria-hidden className={cn("motion-safe:transition-transform", open && "rotate-90")} />
    </IconButton>
  );
}

const Group = ({ title, children }: { title: string; children: React.ReactNode }) => {
  const id = React.useId();
  return (
    <div role="group" aria-labelledby={id} className="grid min-w-0 grid-cols-[minmax(0,1fr)]">
      <h3 id={id} className="py-1 font-semibold">{title}</h3>
      {children}
    </div>
  );
};

/** Choices that stand under one another, each with a real box or dot. Looking for one shows where each match stands. */
export function PickerTree(props: Props) {
  const { title, items, chosen, onChange, disabled, text = "", whenNone, first, none, many } = props;
  const [open, setOpen] = React.useState(() => openAtFirst(items, chosen));
  const name = React.useId();
  const change = (id: string, on: boolean) => {
    // It stays in view in the tree when it was chosen above it, or found.
    setOpen((was) => new Set([...was, ...pathOf(items, id).map((x) => x.id)]));
    onChange(id, on);
  };
  const row = { many, chosen, part: props.part, disabled, name, onChange: change };
  if (text.trim()) return <Found items={items} text={text} whenNone={whenNone} row={row} />;
  const top = (first?.ids ?? []).map((id) => items.find((x) => x.id === id)).filter((x): x is TreeChoice => x !== undefined);
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-4">
      {first && top.length > 0 && <Group title={first.title}>{top.map((x) => <Row key={x.id} {...row} name={`${name}-first`} item={x} path={pathText(items, x.id)} />)}</Group>}
      <Group title={title}>
        {none && <div className="flex"><Gap /><Row {...row} item={{ id: "", in: "", title: none }} /></div>}
        {rowsOf(items, open).map(({ node, depth, has, open: isOpen }) => (
          <div key={node.id} className="flex min-w-0 items-start" style={{ paddingLeft: `${Math.min(depth, DEEPEST)}rem` }}>
            {has ? <Fold item={node} open={isOpen} onFold={() => setOpen((was) => new Set(isOpen ? [...was].filter((id) => id !== node.id) : [...was, node.id]))} /> : <Gap />}
            <Row {...row} item={node} alert={!top.includes(node)} />
          </div>
        ))}
      </Group>
    </div>
  );
}

const Gap = () => <span aria-hidden className="w-control shrink-0 md:w-7" />;

function Found({ items, text, whenNone, row }: { items: TreeChoice[]; text: string; whenNone?: React.ReactNode; row: Omit<RowProps, "item"> }) {
  const { shown, total } = foundIn(items, text);
  if (total === 0) return <div className="grid justify-items-start gap-2 py-4">{whenNone}</div>;
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)]">
      {shown.map((x) => <Row key={x.id} {...row} item={x} text={text} path={pathText(items, x.id)} />)}
      {total > shown.length && <p className="py-2 text-xs text-muted-foreground">Showing {shown.length} of {total}. Keep typing to narrow the results.</p>}
    </div>
  );
}
