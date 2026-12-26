import { useState } from "react";
import { BookOpen, Copy, Eye, EyeOff } from "lucide-react";

import type { OneCatalog } from "@/api/admin/hooks/apiCatalogs";
import { useCatalogKnowledge, useDecideKnowledge, useHideVendorPage, type CatalogKnowledge, type KnowledgeAutomationView, type KnowledgePageView } from "@/api/admin/hooks/apiKnowledge";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { IN_LINE } from "@/components/ui/in-text";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Note, Say } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few, Loaded, withCount } from "@/pages/connections/parts";
import { decided } from "./decided";
import { hasPages, isSetUp } from "./knowledgeFacts";
import { KnowledgeForm } from "./KnowledgeForm";
import { EarlierUpdate, sayUpdate, UpdateItems } from "./KnowledgeUpdate";
import { useKnowledgeLook } from "./useKnowledgeLook";
import { connectionPage, inQuotes, sayNames } from "./words";

interface Props {
  catalog: OneCatalog;
  canChange: boolean;
  go: (path: string) => void;
}
type Shown = Props & { knowledge: CatalogKnowledge };

const trusted = (k: CatalogKnowledge) => k.connections.filter((c) => c.trusted).map((c) => c.name);

/* What keeps the knowledge from being used. */

function ConnectionLinks({ catalog, go, or }: Pick<Props, "catalog" | "go"> & { or?: boolean }) {
  const shown = catalog.connections.slice(0, 4);
  const rest = catalog.connections.length - shown.length;
  const between = (i: number) => {
    if (i === 0) return "";
    return i === shown.length - 1 && rest === 0 ? (or ? " or " : " and ") : ", ";
  };
  return <>{shown.map((c, i) => <span key={c.name}>{between(i)}<InnerLink inText to={connectionPage(c)} go={go}>{c.name}</InnerLink></span>)}{rest > 0 && ` and ${plural(rest, "other")}`}</>;
}

function TrustNote({ catalog, knowledge: k, go }: Shown) {
  if (k.trusted) return null;
  const none = catalog.connections.length === 0;
  if (hasPages(k)) {
    const loaded = k.automations.filter((a) => a.loaders && Object.keys(a.loaders).length > 0).map((a) => inQuotes(a.name));
    return (
      <Note tone="warn" title={`These pages${k.automations.length > 0 ? " and templates" : ""} are hidden.`}>
        No connection of this catalog is trusted.{loaded.length > 0 && ` Automations that load ${sayNames(loaded, ["other library", "other libraries"])} keep running.`}
        {!none && <> Trust <ConnectionLinks catalog={catalog} go={go} or /> to show {k.automations.length > 0 ? "them" : "the pages"} again.</>}
      </Note>
    );
  }
  return (
    <Note tone="warn" title="Nothing has been downloaded yet.">
      {none ? "No connection uses this catalog. Choose the catalog in a connection first, then trust that connection." : <>Pages from the provider are used only when a connection to the API is trusted. Open <ConnectionLinks catalog={catalog} go={go} or /> and set the trust level to “Trusted”.</>}
    </Note>
  );
}

function FailedNote({ catalog, knowledge: k, canChange }: Shown) {
  const look = useKnowledgeLook(catalog.id);
  if (k.last_result !== "failed") return null;
  return (
    <Note tone="error" title="The last check for updates failed.">
      {hasPages(k) && k.last_applied_at ? <>The pages from <When at={k.last_applied_at} className={IN_LINE} /> stay in use.</> : "No pages were imported."} {canChange && k.trusted && <Button type="button" variant="link" size="text" busy={look.looking && "Checking…"} onClick={look.start}>Check again</Button>}
      {k.last_error && <pre className="mt-1.5 max-h-40 overflow-auto rounded-md bg-background px-2.5 py-2 font-mono text-code whitespace-pre-wrap wrap-anywhere">{k.last_error}</pre>}
    </Note>
  );
}

/* An update that waits. */

const NOT_TRUSTED = "Trust a connection to apply the update.";

function WaitingUpdate({ catalog, knowledge: k, canChange }: Shown) {
  const [asking, setAsking] = useState<"use" | "not" | null>(null);
  const update = k.pending;
  if (!update) return null;
  const stays = hasPages(k) ? "The current pages stay in use until you decide." : "The pages stay hidden until you decide.";
  return (
    <SectionCard title="Update available">
      <div className="grid gap-3">
        <p className="wrap-anywhere">The check found {update.report.first ? "the first pages" : "an update"} of {k.vendor || "the provider"} <When at={update.created_at} className={IN_LINE} />: {sayUpdate(update.report)}. {stays}</p>
        <UpdateItems report={update.report} />
        {canChange && (
          <div className="flex flex-wrap gap-2">
            <Button type="button" reason={k.trusted ? undefined : NOT_TRUSTED} onClick={() => setAsking("use")}>Apply update…</Button>
            <Button type="button" variant="outline" onClick={() => setAsking("not")}>Dismiss…</Button>
            {!k.trusted && <p className="w-full text-muted-foreground">{NOT_TRUSTED}</p>}
          </div>
        )}
      </div>
      {asking && <Decide catalog={catalog} knowledge={k} use={asking === "use"} onClose={() => setAsking(null)} />}
    </SectionCard>
  );
}

function Decide({ catalog, knowledge: k, use, onClose }: { catalog: OneCatalog; knowledge: CatalogKnowledge; use: boolean; onClose: () => void }) {
  const decide = useDecideKnowledge(catalog.id);
  // The one that was read when the question was asked.
  const [update] = useState(k.pending!);
  const said = sayUpdate(update.report);
  const run = () => decided(decide.mutateAsync({ change: update.id, use }), use ? "Update applied" : "Update dismissed").then(onClose);
  const using = <>{said.charAt(0).toUpperCase() + said.slice(1)}. People who can use {sayNames(trusted(k).map(inQuotes))} see it immediately.{update.report.pages.some((p) => p.change === "removed") && " Removed pages can no longer be found."} Automations keep using the library version they load.</>;
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={use ? "Apply this update?" : "Dismiss this update?"}
      description={<p>{use ? using : "The update is discarded. You will be asked again when the provider publishes a new one."}</p>}
      confirmLabel={use ? "Apply update" : "Dismiss"}
      cancelLabel="Cancel"
      onConfirm={run}
    />
  );
}

/* The pages and the automations. */

type Standing = "left_out" | "older" | "hidden" | "used" | "nobody";

function standingOf({ status, hidden, version }: { status: string; hidden?: boolean; version?: number }, isTrusted: boolean): Standing {
  if (status !== "serving") return version ? "older" : "left_out";
  if (hidden) return "hidden";
  return isTrusted ? "used" : "nobody";
}

const NEEDS_LOOK: Standing[] = ["left_out", "older", "hidden", "used", "nobody"];

function StandingOf({ standing, isTrusted }: { standing: Standing; isTrusted: boolean }) {
  switch (standing) {
    case "left_out": return <Status word="Skipped" tone="warn" />;
    case "older": return <Status word={isTrusted ? "Older version in use" : "Not visible"} tone="warn" />;
    case "hidden": return <Status word="Hidden" tone="off" />;
    case "used": return <Status word="In use" tone="ok" />;
    default: return <Status word="Not visible" tone="off" />;
  }
}

const SEARCHED = 10;
const ROW = "grid gap-x-4 gap-y-0.5 border-b py-2 last:border-b-0 md:grid-cols-[minmax(0,1fr)_8rem_10rem_2.75rem] md:items-start max-md:relative max-md:pr-12";

function whatPageSays(page: KnowledgePageView, standing: Standing, first: boolean): string {
  if (standing === "older") return `The new version was skipped. Version ${page.version} stays in use. ${page.reason ?? ""}`;
  if (standing === "left_out") return page.reason ?? "";
  return `${first ? "Assistants see this page first. " : ""}${page.summary ?? ""}`;
}

function PageRow({ catalog, page, knowledge: k, canChange, go }: Shown & { page: KnowledgePageView }) {
  const hide = useHideVendorPage(catalog.id);
  const standing = standingOf(page, k.trusted);
  const title = page.title || page.slug;
  const reference = `${catalog.id}/${page.slug}`;
  const turn = () => {
    const shown = k.trusted ? `${inQuotes(title)} is visible again` : `${inQuotes(title)} is no longer hidden. It becomes visible when a connection is trusted.`;
    hide.mutate({ slug: page.slug, hide: !page.hidden, said: page.hidden ? shown : `${inQuotes(title)} is hidden. Updates do not change this.` }, { onError: (e) => toast({ text: `Nothing was changed: ${e.message}` }) });
  };
  return (
    <li className={ROW}>
      <span className="min-w-0">
        {standing === "left_out" ? <b className="wrap-anywhere">{title}</b> : <InnerLink to={`/knowledge/pages/${encodeURIComponent(reference)}`} go={go} className="font-medium">{title}</InnerLink>}
        <span className="block text-muted-foreground wrap-anywhere">{whatPageSays(page, standing, page.slug === k.entry)}</span>
      </span>
      <span className="text-muted-foreground">{page.version > 0 && `Version ${page.version}`}</span>
      <StandingOf standing={standing} isTrusted={k.trusted} />
      <span className="max-md:absolute max-md:top-1 max-md:right-0">
        <ActionMenu
          label={`More actions for ${title}`}
          groups={[
            [{ id: "reference", label: "Copy reference", hint: reference.slice(0, 40), icon: Copy, onSelect: () => copyText(reference, "The reference") }],
            canChange && standing !== "left_out" ? [{ id: "hide", label: page.hidden ? "Show" : "Hide", hint: page.hidden ? undefined : "Removes the page from search results", icon: page.hidden ? Eye : EyeOff, reason: hide.isPending ? "The change is being saved." : undefined, onSelect: turn }] : [],
          ]}
        />
      </span>
    </li>
  );
}

function Pages(props: Shown) {
  const { knowledge: k } = props;
  const [text, setText] = useState("");
  if (k.pages.length === 0) return null;
  const at = (p: KnowledgePageView) => NEEDS_LOOK.indexOf(standingOf(p, k.trusted));
  // A short list keeps the order of the vendor.
  const all = k.pages.length > SEARCHED ? [...k.pages].sort((a, b) => at(a) - at(b)) : k.pages;
  const found = all.filter((p) => `${p.title} ${p.slug} ${p.reason ?? ""}`.toLowerCase().includes(text.trim().toLowerCase()));
  const out = k.pages.filter((p) => standingOf(p, k.trusted) === "left_out").length;
  const older = k.pages.filter((p) => standingOf(p, k.trusted) === "older").length;
  return (
    <SectionCard title={withCount("Pages", k.pages.length)}>
      <div className="grid gap-2">
        <p className="text-muted-foreground">
          {k.trusted ? `Available only to people who can use ${sayNames(trusted(k).map(inQuotes))}, and to their assistants.` : "These pages are not visible now."} The pages are read-only.
          {out > 0 && ` ${plural(out, "page was", "pages were")} skipped.`}{older > 0 && ` ${plural(older, "page has", "pages have")} a new version that was skipped.`}
        </p>
        {k.pages.length > SEARCHED && <SearchInput value={text} onChange={(e) => setText(e.target.value)} placeholder="Search pages" aria-label="Search pages" />}
        {found.length === 0 && <p>No results.</p>}
        <Few items={found} few={SEARCHED} label="Pages" idOf={(p) => p.slug}>{(p) => <PageRow {...props} page={p} />}</Few>
      </div>
    </SectionCard>
  );
}

/** "2 automations load version 3, 1 automation loads the older version 2" */
function sayLoaders({ loaders = {}, version }: KnowledgeAutomationView): string {
  const say = (v: string) => `${plural(loaders[v]!, "automation loads", "automations load")} ${Number(v) === version ? "" : "the older "}version ${v}`;
  return Object.keys(loaders).sort((a, b) => Number(b) - Number(a)).map(say).join(", ");
}

function AutomationRow({ catalog, automation: a, knowledge: k, go }: Shown & { automation: KnowledgeAutomationView }) {
  const standing = standingOf({ status: a.status, version: a.status === "serving" ? a.version : 0 }, k.trusted);
  const opens = a.kind === "template" && standing !== "left_out";
  const loaders = sayLoaders(a);
  return (
    <li className={ROW}>
      <span className="min-w-0">
        {opens ? <InnerLink to={`/automations/templates/${encodeURIComponent(catalog.id)}/${encodeURIComponent(a.name)}`} go={go} className="font-medium">{a.name}</InnerLink> : <b className="wrap-anywhere">{a.name}</b>}
        <span className="block text-muted-foreground wrap-anywhere">{a.reason ?? a.description}</span>
        {loaders && <span className="block text-muted-foreground">{loaders}</span>}
      </span>
      <span className="text-muted-foreground">{a.kind === "library" ? `Library${a.version ? `, version ${a.version}` : ""}` : "Template"}</span>
      <StandingOf standing={standing} isTrusted={k.trusted} />
    </li>
  );
}

function Automations(props: Shown) {
  const { knowledge: k } = props;
  const [text, setText] = useState("");
  if (k.automations.length === 0) return null;
  const found = k.automations.filter((a) => `${a.name} ${a.description ?? ""} ${a.reason ?? ""}`.toLowerCase().includes(text.trim().toLowerCase()));
  return (
    <SectionCard title={withCount("Automations", k.automations.length)}>
      <div className="grid gap-2">
        <p className="text-muted-foreground">Templates can be copied and changed. Libraries are loaded by other automations.</p>
        {k.automations.length > SEARCHED && <SearchInput value={text} onChange={(e) => setText(e.target.value)} placeholder="Search automations" aria-label="Search automations" />}
        {found.length === 0 && <p>No results.</p>}
        <Few items={found} few={SEARCHED} label="Automations" idOf={(a) => a.name}>{(a) => <AutomationRow {...props} automation={a} />}</Few>
      </div>
    </SectionCard>
  );
}

/* The whole tab. */

function NothingYet({ catalog, knowledge: k, canChange }: Shown) {
  const look = useKnowledgeLook(catalog.id);
  if (look.looking) return <p role="status">Reading the provider’s file…</p>;
  const first = !k.last_checked_at;
  const next = k.refresh_interval_seconds ? "The first check runs in a few minutes. You can also start it now." : "Automatic checks are off. Start a check to download the file.";
  return (
    <Say icon={BookOpen} title={first ? "Nothing downloaded yet" : "Nothing in use yet"} actions={canChange && <Button type="button" onClick={look.start}>Check now</Button>}>
      {first ? next : "The first file was dismissed. You will be asked again when the provider changes the file."}
    </Say>
  );
}

function Known(props: Shown) {
  const { knowledge: k } = props;
  const quiet = k.configured && k.trusted && !k.pending && !hasPages(k) && k.last_result !== "failed";
  return (
    <div className="grid gap-3.5">
      <TrustNote {...props} />
      <FailedNote {...props} />
      <WaitingUpdate {...props} />
      <Pages {...props} />
      <Automations {...props} />
      {quiet && <NothingYet {...props} />}
      {k.history.length > 0 && <SectionCard title="Update history"><Few items={k.history} few={4} label="Update history" idOf={(u) => u.id}>{(u) => <EarlierUpdate update={u} />}</Few></SectionCard>}
    </div>
  );
}

function NotSetUp({ catalog, knowledge, canChange }: Shown) {
  const [adding, setAdding] = useState(false);
  return (
    <>
      <Say icon={BookOpen} title="No knowledge from the provider yet" actions={canChange && <Button type="button" onClick={() => setAdding(true)}>Add URL</Button>}>
        Some providers publish pages and automations for assistants: best practices, API limits and ready-made automations. Ask the provider for the URL of the file. It is read when a connection of this catalog is trusted.
      </Say>
      {adding && <KnowledgeForm catalog={catalog} knowledge={knowledge} onClose={() => setAdding(false)} />}
    </>
  );
}

/** What the vendor of an API publishes for assistants, and how it is kept up to date (#3459). */
export function KnowledgeTab(props: Props) {
  const { catalog } = props;
  const read = useCatalogKnowledge(catalog.id, !catalog.portal);
  if (catalog.portal) return <Say icon={BookOpen} title="This catalog has no pages from a provider">Built-in catalogs have their own pages.</Say>;
  return <Loaded from={read} what="The knowledge">{(k) => (isSetUp(k) ? <Known {...props} knowledge={k} /> : <NotSetUp {...props} knowledge={k} />)}</Loaded>;
}
