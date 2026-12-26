import { useState } from "react";
import { Ban, CircleCheck } from "lucide-react";

import type { ToolAccess } from "@/api/admin/hooks/tools";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { ShowAs } from "@/components/ui/document-parts";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useIsMobile } from "@/hooks/useIsMobile";
import { personaPage } from "@/lib/peopleWords";
import { plural, sayCount } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";

const SEARCH_FROM = 12;
const FIRST = 25;

const Rule = ({ name }: { name: string }) => <code className="text-code wrap-anywhere">{name}</code>;

/** The rule that decided, in a sentence. */
function Why({ access: { may, rule, forbidden, no_connection } }: { access: ToolAccess }) {
  if (!rule) return <>{may ? "The persona allows all tools" : "No rule allows this tool"}</>;
  if (forbidden) return <>The rule <Rule name={rule} /> blocks this tool</>;
  if (no_connection) return <>The rule <Rule name={rule} /> allows this tool, but the persona has no access to its connection</>;
  return rule === "*" ? <>The rule <Rule name="*" /> allows all tools</> : <>The rule <Rule name={rule} /> allows this tool</>;
}

function May({ may }: { may: boolean }) {
  const Icon = may ? CircleCheck : Ban;
  return <span className={may ? "inline-flex items-center gap-1.5 text-ok" : "inline-flex items-center gap-1.5"}><Icon aria-hidden className="size-3.5" />{may ? "Yes" : "No"}</span>;
}

const sayPeople = (n: number) => (n ? plural(n, "person", "people") : "No one");

function Cards({ list, go }: { list: ToolAccess[]; go: (path: string) => void }) {
  return (
    <ul aria-label="Personas">
      {list.map((a) => (
        <li key={a.persona} className="grid gap-0.5 border-t py-2 first:border-t-0">
          <span className="flex flex-wrap items-center gap-x-3"><InnerLink to={personaPage(a.persona)} go={go} className="font-medium">{a.name}</InnerLink><May may={a.may} /></span>
          <span className="wrap-anywhere"><Why access={a} /></span>
          {a.people !== undefined && <span className="text-muted-foreground">{sayPeople(a.people)}</span>}
        </li>
      ))}
    </ul>
  );
}

function Rows({ list, counted, go }: { list: ToolAccess[]; counted: boolean; go: (path: string) => void }) {
  return (
    <Table>
      <TableHeader><TableRow><TableHead>Persona</TableHead><TableHead>Access</TableHead><TableHead>Reason</TableHead>{counted && <TableHead>People</TableHead>}</TableRow></TableHeader>
      <TableBody>
        {list.map((a) => (
          <TableRow key={a.persona}>
            <TableCell><InnerLink to={personaPage(a.persona)} go={go}>{a.name}</InnerLink></TableCell>
            <TableCell><May may={a.may} /></TableCell>
            <TableCell className="whitespace-normal"><Why access={a} /></TableCell>
            {counted && <TableCell>{sayPeople(a.people ?? 0)}</TableCell>}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

type Which = "all" | "yes" | "no";
const NONE: Record<Which, string> = { all: "No personas match.", yes: "No persona has access.", no: "All personas have access." };

/** Every persona, whether it may use the tool, and the rule that decides it. */
export function PersonaAccess({ access, go }: { access: ToolAccess[]; go: (path: string) => void }) {
  const phone = useIsMobile();
  const [which, setWhich] = useState<Which>("all");
  const [words, setWords] = useState("");
  const [all, setAll] = useState(false);
  const may = access.filter((a) => a.may).length;
  const find = words.trim().toLowerCase();
  const found = access.filter((a) => a.name.toLowerCase().includes(find) && (which === "all" || a.may === (which === "yes")));
  const list = all ? found : found.slice(0, FIRST);
  if (access.length === 0) {
    return <SectionCard title="Access by persona"><p>No personas have been created in the portal. Personas from the configuration file are listed on the Personas page.</p><InnerLink to="/admin/personas" go={go}>Go to Personas</InnerLink></SectionCard>;
  }
  return (
    <SectionCard title="Access by persona">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
        <ShowAs label="Show personas" value={which} onChange={setWhich} className="max-w-full" options={[{ value: "all", label: `All ${sayCount(access.length)}` }, { value: "yes", label: `Access ${sayCount(may)}` }, { value: "no", label: `No access ${sayCount(access.length - may)}` }]} />
        {access.length > SEARCH_FROM && <SearchInput value={words} onChange={(e) => setWords(e.target.value)} placeholder="Search personas" aria-label="Search personas" />}
        {found.length === 0 && <p className="text-muted-foreground">{NONE[find ? "all" : which]}</p>}
        {found.length > 0 && (phone ? <Cards list={list} go={go} /> : <Rows list={list} counted={access.some((a) => a.people !== undefined)} go={go} />)}
        {found.length > FIRST && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(found.length)}`}</Button>}
        <p className="text-muted-foreground">Open a persona to edit its rules.</p>
      </div>
    </SectionCard>
  );
}
