import * as React from "react";
import { Search } from "lucide-react";

import { quoted } from "@/lib/boardMoves";
import { canStandIn, hits, pathOf, under, type TreeNode } from "@/lib/treeOrder";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { RadioField } from "./choice-field";
import { boxClass } from "./field";
import { Sheet } from "./sheet";

/** What the tree holds, in the words of the page: "page", "pages". */
export interface TreeNoun {
  one: string;
  many: string;
}

const LISTED = 30;
const TOP = "";

interface PlaceOption {
  value: string;
  label: string;
  help?: string;
}

/** Where it could stand, the first 30 of them. What is chosen is among them, however far down it is. */
function placesFor(nodes: TreeNode[], node: TreeNode, text: string, to: string): { options: PlaceOption[]; more: number } {
  const fits = nodes.filter((x) => canStandIn(nodes, node.id, x.id) && (!text || hits(x, text)));
  const shown = fits.slice(0, LISTED);
  const chosen = fits.find((x) => x.id === to);
  if (chosen && !shown.includes(chosen)) shown.unshift(chosen);
  const help = (id: string) => (id === node.in ? "Current location" : pathOf(nodes, id).map((x) => x.title).join(" › ") || "Top level");
  const top = { value: TOP, label: "Top level", help: node.in === TOP ? "Current location" : undefined };
  return {
    options: [...(text ? [] : [top]), ...shown.map((x) => ({ value: x.id, label: x.title, help: help(x.id) }))],
    more: fits.length - shown.length,
  };
}

function whyNot(to: string, node: TreeNode, options: PlaceOption[]): string | undefined {
  if (to === node.in) return "This is the current location. Select another one.";
  return options.some((o) => o.value === to) ? undefined : "Select a location.";
}

const goesAlong = (n: number, noun: TreeNoun) =>
  n > 0 && (n === 1 ? `1 ${noun.one} below it will also be moved.` : `${n} ${noun.many} below it will also be moved.`);

/** Choosing where something goes, for when it is too far to drag. */
export function TreeMove({ nodes, node, noun, onClose, onMove }: {
  nodes: TreeNode[];
  node: TreeNode;
  noun: TreeNoun;
  onClose: () => void;
  onMove: (where: string) => void;
}) {
  const [text, setText] = React.useState("");
  const [to, setTo] = React.useState(node.in);
  const { options, more } = placesFor(nodes, node, text, to);
  return (
    <Sheet
      open
      kind="small"
      title={`Move ${quoted(node.title)}`}
      about={goesAlong(under(nodes, node.id).length, noun)}
      dirty={false}
      onClose={onClose}
      onSubmit={() => onMove(to)}
      footer={<>
        <Button type="button" variant="outline" onClick={onClose}>Cancel</Button>
        <Button type="submit" reason={whyNot(to, node, options)}>Move here</Button>
      </>}
    >
      <TreeSearch noun={noun} value={text} onChange={setText} />
      {options.length > 0
        ? <RadioField label={`New location`} required value={to} onChange={setTo} options={options} />
        : <p className="text-muted-foreground">No {noun.one} matches.</p>}
      {more > 0 && <p className="text-xs text-muted-foreground">and {more.toLocaleString("en-US")} more. Enter a name.</p>}
    </Sheet>
  );
}

export function TreeSearch({ noun, value, onChange, className }: { noun: TreeNoun; value: string; onChange: (text: string) => void; className?: string }) {
  const label = `Search ${noun.many}`;
  return (
    <div className={cn("relative", className)}>
      <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
      <input
        type="search"
        className={cn(boxClass, "pl-8.5")}
        placeholder={label}
        aria-label={label}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== "Escape" || !value) return;
          e.preventDefault();
          e.stopPropagation();
          onChange("");
        }}
      />
    </div>
  );
}
