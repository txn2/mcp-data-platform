import * as React from "react";
import { ArrowLeftRight } from "lucide-react";

import { useComparison, type ComparedPersona } from "@/api/admin/hooks/personaPages";
import { SectionCard } from "@/components/patterns/SectionCard";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { DetailPage } from "@/components/ui/detail";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { usePlaceName } from "@/lib/goBack";
import { listed } from "@/lib/peopleWords";
import type { PortalAccess } from "@/lib/portalAccess";
import { LEVELS, levelName, SWITCHES } from "@/lib/portalParts";
import { plural, sayCount } from "@/lib/values";
import { usePersonaSource } from "./sources";
import { FOR, hasIt, LIST } from "./words";

type Go = (path: string, opts?: { replace?: boolean }) => void;
type Show = "differences" | "everything";

export const comparePage = (a: string, b: string) => `${LIST}/compare?${new URLSearchParams({ a, b })}`;

/** Chooses the personas to put side by side. */
export function PickToCompare({ first, onClose, onCompare }: { first: string | null; onClose: () => void; onCompare: (path: string) => void }) {
  const [a, setA] = React.useState(first);
  const [b, setB] = React.useState<string | null>(null);
  const one = usePersonaSource((p) => (p.name === b ? "It is the second one" : undefined));
  const two = usePersonaSource((p) => (p.name === a ? "It is the first one" : undefined));
  return (
    <Sheet
      open
      kind="small"
      title="Compare personas"
      onClose={onClose}
      dirty={false}
      onSubmit={() => { if (a && b) onCompare(comparePage(a, b)); }}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">Compare</Button></>}
    >
      <PickOneField label="First persona" required missing="Choose a persona." source={one} value={a} onChange={(id) => setA(id)} />
      <PickOneField label="Second persona" required missing="Choose a persona." source={two} value={b} onChange={(id) => setB(id)} />
    </Sheet>
  );
}

/** Two personas side by side, first only where they differ. */
export function ComparePersonas({ a, b, onNavigate }: { a: string; b: string; onNavigate: Go }) {
  const { data, error, refetch } = useComparison(a, b);
  const name = data ? `${data.a.display_name} and ${data.b.display_name}` : "Compare personas";
  usePlaceName(name);
  const [show, setShow] = React.useState<Show>("differences");
  const [picking, setPicking] = React.useState(!a || !b);
  const frame = { crumbs: [{ label: "Personas", onOpen: () => onNavigate(LIST) }], name, word: "comparison" };
  const pick = picking && <PickToCompare first={a || null} onClose={() => { setPicking(false); if (!a || !b) onNavigate(LIST); }} onCompare={(path) => { setPicking(false); onNavigate(path, { replace: true }); }} />;
  if (!data) {
    if ((error as { status?: number } | null)?.status === 404) return <DetailPage {...frame} gone={{ kind: "unknown", why: "One of the two personas was deleted, or the link is wrong." }} />;
    return <><DetailPage {...frame} load={error ? "failed" : "loading"} onAgain={() => void refetch()} />{pick}</>;
  }
  return (
    <>
      <DetailPage
        {...frame}
        actions={<><Button type="button" variant="outline" onClick={() => onNavigate(comparePage(b, a), { replace: true })}><ArrowLeftRight aria-hidden />Swap</Button><Button type="button" variant="outline" onClick={() => setPicking(true)}>Choose others</Button></>}
      >
        <SegmentedControl<Show> label="What to show" options={[{ value: "differences", label: "Differences", text: "Differences" }, { value: "everything", label: "Everything", text: "Everything" }]} value={show} onChange={setShow} className="justify-self-start" />
        <Sides {...data} all={show === "everything"} />
      </DetailPage>
      {pick}
    </>
  );
}

type Line = [label: string, a: string, b: string];

const yes = (on: boolean) => (on ? "Yes" : "No");
const place = ({ rank }: ComparedPersona) => `${rank.position} of ${rank.of}`;
const texts = ({ own_description: d, own_instructions: i }: ComparedPersona) => {
  if (!d && !i) return "None of its own";
  return `Has ${listed([d && "a description", i && "instructions"].filter(Boolean) as string[])} of its own`;
};

const about = (a: ComparedPersona, b: ComparedPersona): Line[] => [
  ["For", FOR[a.for].label, FOR[b.for].label], ["People", hasIt(a), hasIt(b)], ["Place in the order", place(a), place(b)], ["Can share what they own", yes(a.sharing), yes(b.sharing)],
  ["Can message people", yes(a.messages), yes(b.messages)], ["Description and instructions", texts(a), texts(b)], ["Rules for API operations", a.api_rules ? sayCount(a.api_rules) : "None", b.api_rules ? sayCount(b.api_rules) : "None"],
];

const inPortal = (a: PortalAccess, b: PortalAccess): Line[] => [
  ...LEVELS.map(({ id, label }): Line => [label, levelName(id, a[id]), levelName(id, b[id])]),
  ...SWITCHES.map(({ id, label }): Line => [label, yes(Boolean(a[id])), yes(Boolean(b[id]))]),
];

function Sides({ a, b, all }: { a: ComparedPersona; b: ComparedPersona; all: boolean }) {
  return (
    <>
      <Lines title="About them" a={a} b={b} lines={about(a, b)} all={all} />
      <Both title="Roles that give it" words={["role", "roles"]} a={a} b={b} of={(p) => p.roles} all={all} />
      <Both title="Tools" words={["tool", "tools"]} a={a} b={b} of={(p) => p.tools} all={all} />
      <Both title="Connections" words={["connection", "connections"]} a={a} b={b} of={(p) => p.connections} all={all} />
      <Lines title="In the portal" a={a} b={b} lines={inPortal(a.portal, b.portal)} all={all} />
    </>
  );
}

function Lines({ title, a, b, lines, all }: { title: string; a: ComparedPersona; b: ComparedPersona; lines: Line[]; all: boolean }) {
  const shown = all ? lines : lines.filter(([, x, y]) => x !== y);
  const row = "grid gap-x-4 gap-y-0.5 border-b py-1.5 last:border-b-0 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)] wrap-anywhere";
  return (
    <SectionCard title={title}>
      {shown.length === 0 ? <p>No difference.</p> : (
        <dl>
          <div aria-hidden className={`${row} font-semibold max-md:hidden`}><span /><span className="line-clamp-2">{a.display_name}</span><span className="line-clamp-2">{b.display_name}</span></div>
          {shown.map(([label, x, y]) => (
            <div key={label} className={row}>
              <dt className="text-muted-foreground max-md:font-medium">{label}</dt>
              {[[a, x] as const, [b, y] as const].map(([p, value]) => <dd key={p.name}><span className="text-muted-foreground md:sr-only">{p.display_name}: </span>{value}</dd>)}
            </div>
          ))}
        </dl>
      )}
    </SectionCard>
  );
}

const FIRST = 8;

function Both({ title, words, a, b, of, all }: { title: string; words: [string, string]; a: ComparedPersona; b: ComparedPersona; of: (p: ComparedPersona) => string[]; all: boolean }) {
  const [x, y] = [of(a), of(b)];
  const [onlyA, onlyB, both] = [x.filter((n) => !y.includes(n)), y.filter((n) => !x.includes(n)), x.filter((n) => y.includes(n))];
  if (!all && onlyA.length + onlyB.length === 0) return null;
  return (
    <SectionCard title={title}>
      <dl className="grid gap-2">
        <Names label={`Only ${a.display_name}`} names={onlyA} />
        <Names label={`Only ${b.display_name}`} names={onlyB} />
        {all || both.length === 0 ? <Names label="Both" names={both} /> : <div><dt className="text-muted-foreground">Both</dt><dd>{plural(both.length, ...words)}</dd></div>}
      </dl>
    </SectionCard>
  );
}

function Names({ label, names }: { label: string; names: string[] }) {
  const [open, setOpen] = React.useState(false);
  return (
    <div className="wrap-anywhere">
      <dt className="text-muted-foreground">{label}</dt>
      <dd>
        {names.length === 0 ? "None" : (open ? names : names.slice(0, FIRST)).join(", ")}
        {names.length > FIRST && <> <Button type="button" variant="link" size="text" onClick={() => setOpen(!open)}>{open ? "Show fewer" : `and ${sayCount(names.length - FIRST)} more`}</Button></>}
      </dd>
    </div>
  );
}
