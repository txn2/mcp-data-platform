import { useState, type ReactNode } from "react";
import { Pencil, X } from "lucide-react";

import { versionOf, type CatalogTable, type ItemChange } from "@/api/portal/hooks/catalogTables";
import { Button, IconButton } from "@/components/ui/button";
import { Few } from "../parts/Few";
import type { Navigate } from "../parts/KnowledgeFrame";
import { RefLink } from "../parts/RefLink";
import { Part } from "../parts/ThingPage";
import type { CatalogWriting } from "../parts/useCatalogWriting";
import { DomainForm, FactForm, OwnerForm, TagsForm, TermsForm, type TableFormProps } from "./TableForms";
import { roleOf } from "./words";

interface AboutProps {
  table: CatalogTable;
  nameOf: (value: string) => string;
  writing: CatalogWriting;
  onNavigate: Navigate;
}

type Asked = "owner" | "domain" | "tags" | "terms" | { fact?: string };

interface Line {
  id: string;
  body: ReactNode;
  /** What taking it off is called, and what it does: one entry of several, or something else. */
  off?: { name: string; label?: string; item?: Omit<ItemChange, "reference" | "action">; run?: () => void };
  onEdit?: { label: string; run: () => void };
}

/** One kind of fact: its name, the way to change it, and what there is. */
function Group({ title, none, act, lines, limit, table, writing }: { title: string; none: string; act?: { label: string; about: string; run: () => void }; lines: Line[]; limit: number } & Pick<AboutProps, "table" | "writing">) {
  const takeOff = ({ name, item, run }: NonNullable<Line["off"]>) => (item ? void writing.takeOff({ ...item, reference: table.reference }, `${name} is taken off`) : run?.());
  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-0.5 border-b pb-2.5 last:border-b-0 last:pb-0">
      <div className="flex min-h-control items-center justify-between gap-2 md:min-h-7">
        <h3 className="font-medium">{title}</h3>
        {act && table.writable && <Button type="button" variant="link" className="max-md:min-w-11 px-0" aria-label={act.about} onClick={act.run}>{act.label}</Button>}
      </div>
      {lines.length === 0 && <p className="text-muted-foreground">{none}</p>}
      <Few items={lines} limit={limit}>
        {(shown) => shown.length > 0 && (
          <ul aria-label={title}>
            {shown.map(({ id, body, off, onEdit }) => (
              <li key={id} className="flex items-center gap-1 border-b py-1 last:border-b-0">
                <div className="min-w-0 flex-1 wrap-anywhere">{body}</div>
                {onEdit && table.writable && <IconButton label={onEdit.label} onClick={onEdit.run}><Pencil aria-hidden /></IconButton>}
                {off && table.writable && <IconButton label={off.label ?? `Take ${off.name} off`} onClick={() => takeOff(off)}><X aria-hidden /></IconButton>}
              </li>
            ))}
          </ul>
        )}
      </Few>
    </section>
  );
}

function ownerLines({ table, nameOf }: AboutProps): Line[] {
  return (table.aspects.owners ?? []).map((o) => ({
    id: `${o.owner} ${o.type ?? ""}`,
    body: <><bdi>{nameOf(o.owner)}</bdi><div className="text-xs text-muted-foreground">{roleOf(o.type)}</div></>,
    off: { name: nameOf(o.owner), item: { aspect: "owners", item: o, was: o } },
  }));
}

function factLines({ table }: AboutProps, change: (fact: string) => void): Line[] {
  const written = Object.entries(table.aspects.custom_properties ?? {}).map(([name, value]): Line => ({
    id: name,
    body: <><div className="text-xs text-muted-foreground">{name}</div>{value}</>,
    onEdit: { label: `Change ${name}`, run: () => change(name) },
    off: { name, label: `Take ${name} out`, item: { aspect: "custom_properties", item: { name, value }, was: { name, value } } },
  }));
  // These come from the source of the table, and are changed there.
  const found = Object.entries(table.aspects.structured_properties ?? {}).map(([name, values]): Line => ({ id: `s ${name}`, body: <><div className="text-xs text-muted-foreground">{name}</div>{values.join(", ")}</> }));
  return [...written, ...found];
}

function Forms({ asked, ...props }: TableFormProps & { asked: Asked }) {
  if (typeof asked === "object") return <FactForm {...props} fact={asked.fact} />;
  const Form = { owner: OwnerForm, domain: DomainForm, tags: TagsForm, terms: TermsForm }[asked];
  return <Form {...props} />;
}

/** Who looks after a table, where it belongs, and what else is known about it. */
export function AboutTable(props: AboutProps) {
  const { table, nameOf, writing, onNavigate } = props;
  const { domain, tags = [], glossary_terms: terms = [] } = table.aspects;
  const [asked, setAsked] = useState<Asked | null>(null);
  const shared = { table, writing };
  const link = (reference: string, name: string, kind: string) => <RefLink reference={reference} name={name} kind={kind} onNavigate={onNavigate} />;
  const facts = factLines(props, (fact) => setAsked({ fact }));
  /** What a kind of fact that has some already is changed with, and one that has none. */
  const act = (has: boolean, what: string, asks: Asked, first = "Add") => ({ label: has ? "Change" : first, about: has ? `Change the ${what}` : `${first} ${first === "Add" ? what : `a ${what}`}`, run: () => setAsked(asks) });
  return (
    <Part title="About it">
      <Group {...shared} title="Who looks after it" none="Nobody yet." act={{ label: "Add", about: "Add somebody who looks after it", run: () => setAsked("owner") }} lines={ownerLines(props)} limit={4} />
      <Group {...shared} title="Domain" none="None." act={act(Boolean(domain), "domain", "domain", "Choose")} limit={1}
        lines={domain ? [{ id: domain, body: link(domain, nameOf(domain), "domain"), off: { name: nameOf(domain), run: () => void writing.clear(table.reference, "domain", versionOf(table.versions, "domain"), `${nameOf(domain)} is taken off`) } }] : []} />
      <Group {...shared} title="Tags" none="None." act={act(tags.length > 0, "tags", "tags")} limit={6}
        lines={tags.map((t) => ({ id: t, body: link(`mcp:tag:${t}`, t, "tag"), off: { name: t, item: { aspect: "tags", item: t } } }))} />
      <Group {...shared} title="Terms" none="None." act={act(terms.length > 0, "terms", "terms")} limit={4}
        lines={terms.map((t) => ({ id: t, body: link(t, nameOf(t), "glossary_term"), off: { name: nameOf(t), item: { aspect: "glossary_terms", item: t } } }))} />
      <Group {...shared} title="More facts" none="For example, when the table is loaded or how long rows are kept." act={{ label: "Add", about: "Add a fact", run: () => setAsked({}) }} lines={facts} limit={4} />
      {asked && <Forms asked={asked} table={table} nameOf={nameOf} writing={writing} onClose={() => setAsked(null)} />}
    </Part>
  );
}
