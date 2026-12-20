import { useMemo, useState } from "react";
import { ChevronDown, ChevronLeft } from "lucide-react";
import { useFilterGroups, type AttributeGroup, type AttributeKind } from "@/api/portal/hooks/attributes";
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";
import { AttributeTermForm } from "./AttributeTermForm";
import { ManagersLock } from "./AttributeValues";
import { attributeRef } from "./attributeFormat";
import { findAttribute, MAX_TERMS, parseTerm, withTerm } from "./attributeTerms";

// AttributeFilter is the Attributes filter every list carries beside Project
// (#3156, #3157): find an attribute, say what its value must be, apply. The
// attributes offered are the ones the server lets this person filter by: what
// the listed items can hold, and what the projects they are in can.
export function AttributeFilter({ kind, terms, onChange }: { kind?: AttributeKind; terms: string[]; onChange: (terms: string[]) => void }) {
  const [open, setOpen] = useState(false);
  const [chosen, setChosen] = useState("");
  const data = useFilterGroups(kind).data;
  const groups = useMemo(() => (data ?? []).filter((g) => g.attributes.length > 0), [data]);
  if (groups.length === 0 && terms.length === 0) return null;
  const found = chosen ? findAttribute(groups, chosen) : undefined;
  const close = (o: boolean) => {
    setOpen(o);
    setChosen("");
  };
  return (
    <DropdownMenu open={open} onOpenChange={close}>
      <DropdownMenuTrigger asChild>
        <button type="button" className={cn("inline-flex h-9 shrink-0 items-center gap-1 rounded-md border bg-background px-3 text-sm", terms.length > 0 && "border-primary text-primary")}>
          Attributes{terms.length > 0 && `: ${terms.length}`}
          <ChevronDown className="size-4" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-72 overflow-visible p-2">
        {/* The menu's own letter keys and Tab would otherwise take what is typed here. */}
        <div onKeyDown={(e) => e.key !== "Escape" && e.stopPropagation()}>
          {found ? (
            <>
              <button type="button" className="mb-1 flex items-center gap-1 text-xs text-muted-foreground hover:underline" onClick={() => setChosen("")}>
                <ChevronLeft className="size-3.5" />
                All attributes
              </button>
              <AttributeTermForm
                key={found.ref}
                found={found}
                current={terms.map(parseTerm).find((t) => t.attribute === found.ref)}
                onApply={(t) => {
                  onChange(withTerm(terms, t));
                  close(false);
                }}
              />
            </>
          ) : (
            <Picker groups={groups} full={terms.length >= MAX_TERMS} used={terms.map((t) => parseTerm(t).attribute)} onPick={setChosen} />
          )}
        </div>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** Picker lists the attributes by group, narrowed by what is typed. */
function Picker({ groups, full, used, onPick }: { groups: AttributeGroup[]; full: boolean; used: string[]; onPick: (ref: string) => void }) {
  const [q, setQ] = useState("");
  const needle = q.trim().toLowerCase();
  const shown = groups
    .map((g) => ({ ...g, attributes: g.attributes.filter((a) => a.label.toLowerCase().includes(needle) || g.label.toLowerCase().includes(needle)) }))
    .filter((g) => g.attributes.length > 0);
  return (
    <>
      <label className="text-sm font-medium" htmlFor="find-attribute">
        Find an attribute
      </label>
      <Input id="find-attribute" type="search" placeholder="Billing code, Phase…" value={q} onChange={(e) => setQ(e.target.value)} className="my-1.5 h-8" />
      <div className="max-h-72 overflow-auto">
        {shown.map((g) => (
          <section key={g.key} aria-label={g.label}>
            <h4 className="py-1 text-xs text-muted-foreground">{g.label}</h4>
            {g.attributes.map((a) => {
              const ref = attributeRef(g.key, a.key);
              return (
                <button
                  key={a.key}
                  type="button"
                  disabled={full && !used.includes(ref)}
                  className="block w-full rounded px-2 py-1.5 text-left text-sm hover:bg-accent disabled:opacity-50"
                  onClick={() => onPick(ref)}
                >
                  {a.label}
                  {a.visibility === "managers" && <ManagersLock />}
                </button>
              );
            })}
          </section>
        ))}
        {shown.length === 0 && <p className="py-2 text-sm text-muted-foreground">No attribute has that name.</p>}
        {full && <p className="py-2 text-xs text-muted-foreground">A list takes {MAX_TERMS} filters at once. Remove one to add another.</p>}
      </div>
    </>
  );
}
