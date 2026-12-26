import { useState } from "react";
import { FileCode, List, Pencil, Plus, TextSearch, Trash2, Upload } from "lucide-react";

import { usePrepareSearch, type ApiDescription, type OneCatalog } from "@/api/admin/hooks/apiCatalogs";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Note, Say } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { Status } from "@/components/ui/status";
import { toast } from "@/lib/toast";
import { plural, sayCount } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { AboutDescription } from "./descriptionFacts";
import { AddDescription, EditDescription, ReplaceDescription } from "./DescriptionForms";
import { DeleteDescription } from "./DeleteDescription";
import { DescriptionText } from "./DescriptionText";
import { useLook, VendorChanges } from "./VendorChanges";
import { WaitingChange } from "./WaitingChange";
import { descriptionPage, FORMATS, operationsPage, pageOf, sayEvery, sayNames, SOURCES, STATE_ORDER, STATES } from "./words";

interface Props {
  catalog: OneCatalog;
  canChange: boolean;
  go: (path: string) => void;
}
type One = Props & { description: ApiDescription };

/* What is wrong, or what still goes on. */

const Said = ({ text }: { text: string }) => <pre className="mt-1.5 max-h-40 overflow-auto rounded-md bg-background px-2.5 py-2 font-mono text-code whitespace-pre-wrap wrap-anywhere">{text}</pre>;

function SearchFailed({ catalog, description: d, canChange }: One) {
  const prepare = usePrepareSearch(catalog.id);
  const again = () => prepare.mutate(d.name, {
    onSuccess: () => toast({ text: "The search index is being built again" }),
    onError: (e) => toast({ text: `The indexing could not be started: ${e.message}` }),
  });
  return (
    <Note tone="error" title="Search by meaning is not available for its operations.">
      They can be found only by exact words.{d.search.tries ? ` Indexing failed ${plural(d.search.tries, "time")}.` : ""} {canChange && <Button type="button" variant="link" size="text" busy={prepare.isPending && "Starting…"} onClick={again}>Try again</Button>}
      {d.search.error && <Said text={d.search.error} />}
    </Note>
  );
}

function LookFailed({ catalog, description: d, canChange }: One) {
  const look = useLook(catalog, d);
  return (
    <Note tone="warn" title="The last check for changes failed.">
      Connections keep using the current description. {canChange && <Button type="button" variant="link" size="text" busy={look.looking && "Checking…"} onClick={look.start}>Check again</Button>}
      {d.looks?.error && <Said text={d.looks.error} />}
    </Note>
  );
}

function Preparing({ description: { search, operations } }: { description: ApiDescription }) {
  if (search.tries) return <Note tone="warn" title="The search index is being built.">{plural(search.tries, "attempt")} failed. It is retried automatically.{search.error && <Said text={search.error} />}</Note>;
  if (search.state === "waiting") return <Note title="Waiting to be indexed for search.">Until then, its operations can be found only by exact words.</Note>;
  return <Note title={<>Building the search index: {sayCount(search.done)} of {plural(operations, "operation")}.</>}>Until then, the others can be found only by exact words.</Note>;
}

function Trouble(props: One) {
  const { description: d } = props;
  return (
    <>
      {d.search.state === "failed" && <SearchFailed {...props} />}
      {d.looks?.error && <LookFailed {...props} />}
      {d.operations === 0 && <Note tone="warn" title="This description has no operations.">Its connections offer no operations from it. Replace it with a complete description.</Note>}
      {d.operations > 0 && (d.search.state === "waiting" || d.search.state === "preparing") && <Preparing description={d} />}
    </>
  );
}

/* What can be done with one. */

type Doing = { what: "edit" | "replace" | "delete" | "text"; description: ApiDescription } | null;

const settable = (d: ApiDescription) => d.format !== "graphql" || d.source === "url";

function Menu({ catalog, description: d, canChange, go, onDo, several }: One & { onDo: (doing: Doing) => void; several: boolean }) {
  const act = (what: NonNullable<Doing>["what"]) => () => onDo({ what, description: d });
  const change: Action[] = [
    ...(settable(d) ? [{ id: "edit", label: "Edit…", icon: Pencil, onSelect: act("edit") }] : []),
    { id: "replace", label: "Replace…", hint: "From a file, pasted text or a URL", icon: Upload, onSelect: act("replace") },
  ];
  return (
    <ActionMenu
      label={`More actions for ${d.title}`}
      groups={[
        [
          ...(several ? [{ id: "open", label: "Open", icon: FileCode, onSelect: () => go(descriptionPage(catalog.id, d.name)) }] : []),
          { id: "text", label: "View source", icon: TextSearch, onSelect: act("text") },
          { id: "operations", label: "View operations", hint: "Opens the APIs page", icon: List, onSelect: () => go(operationsPage(catalog.id)) },
        ],
        canChange ? change : [],
      ]}
      destructive={canChange ? [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: act("delete") }] : undefined}
    />
  );
}

function Windows({ doing, catalog, onClose, go }: { doing: Doing; catalog: OneCatalog; onClose: () => void; go: Props["go"] }) {
  if (!doing) return null;
  const at = { catalog, description: doing.description, onClose };
  if (doing.what === "edit") return <EditDescription {...at} />;
  if (doing.what === "replace") return <ReplaceDescription {...at} />;
  if (doing.what === "text") return <DescriptionText {...at} />;
  return <DeleteDescription {...at} onDeleted={() => { onClose(); go(pageOf(catalog.id, "descriptions")); }} />;
}

const StateOf = ({ description: { state } }: { description: ApiDescription }) => <Status word={STATES[state].word} tone={STATES[state].tone} />;

/** What needs a decision or an answer comes before how the portal keeps up with the vendor. */
const Parts = (props: One) => (
  <>
    <Trouble {...props} />
    <WaitingChange {...props} />
    <VendorChanges {...props} />
  </>
);

const byNeed = (a: ApiDescription, b: ApiDescription) => STATE_ORDER.indexOf(a.state) - STATE_ORDER.indexOf(b.state);
const SEARCHED = 8;
const ROW = "grid gap-x-4 gap-y-0.5 border-b py-2 last:border-b-0 md:grid-cols-[minmax(0,1.6fr)_minmax(0,1.3fr)_6rem_minmax(0,1fr)_minmax(0,0.9fr)_2.75rem] md:items-start max-md:relative max-md:pr-12";

function Row({ description: d, menu, ...props }: One & { menu: React.ReactNode }) {
  const looks = d.source === "url" || d.looks?.vendor_url;
  return (
    <li className={ROW}>
      <span className="min-w-0"><InnerLink to={descriptionPage(props.catalog.id, d.name)} go={props.go} className="font-medium">{d.title}</InnerLink><span className="block text-muted-foreground wrap-anywhere">{d.name}</span></span>
      <StateOf description={d} />
      <span>{sayCount(d.operations)}<span className="md:hidden"> {d.operations === 1 ? "operation" : "operations"}</span></span>
      <span>{SOURCES[d.source]}<span className="block text-muted-foreground">{FORMATS[d.format]}</span></span>
      <span className="max-md:hidden">{looks ? sayEvery(d.looks?.every_seconds ?? 0) : "Off"}</span>
      <span className="max-md:absolute max-md:top-1 max-md:right-0">{menu}</span>
    </li>
  );
}

function Several({ catalog, canChange, go, add, onDo }: Props & { add: React.ReactNode; onDo: (doing: Doing) => void }) {
  const [text, setText] = useState("");
  const all = catalog.api_descriptions;
  const found = all.filter((d) => `${d.name} ${d.title} ${FORMATS[d.format]}`.toLowerCase().includes(text.trim().toLowerCase())).sort(byNeed);
  const work = all.filter((d) => d.state !== "ready").length;
  return (
    <SectionCard title={<>{plural(all.length, "description")}{work > 0 && <span className="font-normal text-muted-foreground">, {work === 1 ? "1 needs attention" : `${sayCount(work)} need attention`}</span>}</>} action={add}>
      <div className="grid gap-2">
        {all.length > SEARCHED && <SearchInput value={text} onChange={(e) => setText(e.target.value)} placeholder="Search descriptions" aria-label="Search descriptions" />}
        <div aria-hidden className={`${ROW} py-1 text-xs text-muted-foreground max-md:hidden`}><span>Description</span><span>Status</span><span>Operations</span><span>Source</span><span>Checks for changes</span><span /></div>
        {found.length === 0 && <p>No results.</p>}
        <ul aria-label="API descriptions">{found.map((d) => <Row key={d.name} catalog={catalog} canChange={canChange} go={go} description={d} menu={<Menu catalog={catalog} description={d} canChange={canChange} go={go} onDo={onDo} several />} />)}</ul>
      </div>
    </SectionCard>
  );
}

function None({ catalog, add }: { catalog: OneCatalog; add: React.ReactNode }) {
  const users = catalog.connections;
  return (
    <Say icon={FileCode} title="No API description yet" actions={add}>
      An API description lists the operations of an API: OpenAPI, Swagger, WSDL or GraphQL.{users.length > 0 && ` ${sayNames(users.map((c) => c.name))} ${users.length === 1 ? "offers" : "offer"} no operations until you add one.`}
    </Say>
  );
}

/** The descriptions of a catalog. One is shown on the page at once, several as a list. */
export function DescriptionsTab({ open, ...props }: Props & { /** The one that is open beside the list. */ open?: string }) {
  const { catalog, canChange, go } = props;
  const [adding, setAdding] = useState(false);
  const [doing, setDoing] = useState<Doing>(null);
  const all = catalog.api_descriptions;
  const add = canChange && <Button type="button" variant={all.length ? "outline" : "default"} onClick={() => setAdding(true)}><Plus aria-hidden />Add API description</Button>;
  const only = all.length === 1 ? all[0] : undefined;
  const beside = !only && all.find((d) => d.name === open);
  return (
    <div className="grid gap-3.5">
      {all.length === 0 && <None catalog={catalog} add={add} />}
      {only && (
        <>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
            <h2 className="min-w-0 text-base font-semibold wrap-anywhere">{only.title}</h2>
            <StateOf description={only} />
            <span className="ml-auto flex items-center gap-2 max-md:ml-0">{add}<Menu {...props} description={only} onDo={setDoing} several={false} /></span>
          </div>
          <Parts {...props} description={only} />
        </>
      )}
      {all.length > 1 && <Several {...props} add={add} onDo={setDoing} />}
      {beside && (
        <Sheet open kind="side" modal wide icon={FileCode} dirty={false} title={beside.title} about={<StateOf description={beside} />} onClose={() => go(pageOf(catalog.id, "descriptions"))}>
          <div className="grid gap-3.5">
            <Trouble {...props} description={beside} />
            <WaitingChange {...props} description={beside} />
            <AboutDescription {...props} description={beside}><VendorChanges {...props} description={beside} /></AboutDescription>
          </div>
        </Sheet>
      )}
      {adding && <AddDescription catalog={catalog} onClose={() => setAdding(false)} onAdded={() => { setAdding(false); go(pageOf(catalog.id, "descriptions")); }} />}
      <Windows doing={doing} catalog={catalog} onClose={() => setDoing(null)} go={go} />
    </div>
  );
}
