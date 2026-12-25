import * as React from "react";
import { Columns2, Copy, CopyPlus, Link } from "lucide-react";

import { usePersonaPage, type PersonaPage as OnePersona } from "@/api/admin/hooks/personaPages";
import { ActionMenu } from "@/components/ui/action-menu";
import { DetailPage } from "@/components/ui/detail";
import { Note } from "@/components/ui/say";
import { copyLink, copyText } from "@/lib/copyLink";
import { usePlaceName } from "@/lib/goBack";
import { inBase } from "@/lib/inApp";
import { askToLeave } from "@/lib/navigationGuard";
import { personaPage } from "@/lib/peopleWords";
import { ApiTab } from "./ApiTab";
import { PickToCompare } from "./ComparePersonas";
import { InstructionsTab } from "./InstructionsTab";
import { NewPersona } from "./NewPersona";
import { Overview, type OverviewForm } from "./Overview";
import { ChangeAbout, ChangeOrder, ChangeRoles } from "./OverviewSheets";
import { PeopleTab } from "./PeopleTab";
import { removeAction } from "./PersonasPage";
import { PortalTab } from "./PortalTab";
import { RemovePersona } from "./RemovePersona";
import { ToolsTab } from "./ToolsTab";
import { FOR, hasIt, LIST } from "./words";

type Go = (path: string, opts?: { replace?: boolean }) => void;
type Doing = OverviewForm | "copy" | "compare" | "remove";
const OVERVIEW = "overview";

const isMissing = (error: Error | null) => (error as { status?: number } | null)?.status === 404;

interface PageProps {
  name: string;
  tab: string;
  currentPath: string;
  onNavigate: Go;
}

/** One persona: what it is, who has it, and what it allows, each part in a tab of its own (#3480 to #3483). */
export function PersonaPage({ name, tab, currentPath, onNavigate }: PageProps) {
  const { data, error, refetch } = usePersonaPage(name);
  const [deleted, setDeleted] = React.useState("");
  const shown = data ? data.display_name : name;
  usePlaceName(shown);
  const frame = { crumbs: [{ label: "Personas", onOpen: () => onNavigate(LIST) }], name: shown, word: "persona" };
  if (deleted) return <DetailPage {...frame} name={deleted} gone={{ kind: "deleted" }} />;
  if (data) return <Whole p={data} frame={frame} tab={tab || OVERVIEW} currentPath={currentPath} go={onNavigate} onDeleted={() => setDeleted(data.display_name)} />;
  if (isMissing(error)) return <DetailPage {...frame} gone={{ kind: "unknown", why: "It was deleted, or the link is wrong." }} />;
  return <DetailPage {...frame} load={error ? "failed" : "loading"} onAgain={() => void refetch()} />;
}

function peopleLabel(p: OnePersona): string {
  if (p.for !== "program") return "People";
  return p.people > 0 ? "People and API keys" : "API keys";
}

function tabsOf(p: OnePersona, currentPath: string, go: Go, onDo: (form: OverviewForm) => void) {
  const page = (tab: string) => personaPage(p.name, tab === OVERVIEW ? undefined : tab);
  const toTab = (tab: string) => go(page(tab), { replace: true });
  return [
    { id: OVERVIEW, label: "Overview", content: <Overview p={p} go={go} onTab={toTab} onDo={onDo} /> },
    { id: "people", label: peopleLabel(p), content: <PeopleTab p={p} currentPath={currentPath} go={go} /> },
    ...(p.for === "external" ? [] : [{ id: "instructions", label: "Instructions", content: <InstructionsTab p={p} /> }]),
    { id: "tools", label: "Tools and connections", content: <ToolsTab p={p} /> },
    { id: "api", label: "API operations", content: <ApiTab p={p} go={go} /> },
    { id: "portal", label: "Portal", content: <PortalTab p={p} go={go} onTab={toTab} /> },
  ];
}

interface WholeProps {
  p: OnePersona;
  frame: React.ComponentProps<typeof DetailPage>;
  tab: string;
  currentPath: string;
  go: Go;
  onDeleted: () => void;
}

function Whole({ p, frame, tab, currentPath, go, onDeleted }: WholeProps) {
  const [doing, setDoing] = React.useState<Doing | null>(null);
  const tabs = tabsOf(p, currentPath, go, setDoing);
  return (
    <>
      <DetailPage
        {...frame}
        about={[FOR[p.for].label, hasIt(p), p.administrator && "Administration"].filter(Boolean).join(" · ")}
        notice={<From p={p} />}
        actions={<Menu p={p} onDo={setDoing} />}
        tabs={tabs}
        tab={tabs.some((t) => t.id === tab) ? tab : OVERVIEW}
        onTab={(id) => askToLeave(() => go(personaPage(p.name, id === OVERVIEW ? undefined : id), { replace: true }))}
      />
      {doing && <Do p={p} doing={doing} onClose={() => setDoing(null)} go={go} onDeleted={onDeleted} />}
    </>
  );
}

/** Where it is set, which decides whether and how it can be changed here. */
function From({ p }: { p: OnePersona }) {
  if (!p.editable) return <Note title="Personas are set in the configuration file of the server.">Change this one there. It cannot be changed here.</Note>;
  if (p.set_in !== "file") return null;
  return <Note title="This persona comes from the configuration file.">You can change it here. From then on the version of the portal counts, and changes in the file no longer reach it.</Note>;
}

function Menu({ p, onDo }: { p: OnePersona; onDo: (doing: Doing) => void }) {
  return (
    <ActionMenu
      label="More for this persona"
      groups={[
        [
          { id: "copy", label: "Copy the short name", icon: Copy, onSelect: () => copyText(p.name, "The short name") },
          { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(personaPage(p.name))) },
          { id: "compare", label: "Compare with…", icon: Columns2, reason: p.order.length < 2 ? "There is no other persona" : undefined, onSelect: () => onDo("compare") },
          ...(p.editable ? [{ id: "like", label: "Make a copy…", icon: CopyPlus, onSelect: () => onDo("copy") }] : []),
        ],
      ]}
      destructive={p.editable ? [removeAction(p, () => onDo("remove"))] : undefined}
    />
  );
}

function Do({ p, doing, onClose, go, onDeleted }: { p: OnePersona; doing: Doing; onClose: () => void; go: Go; onDeleted: () => void }) {
  switch (doing) {
    case "about": return <ChangeAbout p={p} onClose={onClose} />;
    case "roles": return <ChangeRoles p={p} onClose={onClose} />;
    case "order": return <ChangeOrder p={p} onClose={onClose} />;
    case "copy": return <NewPersona like={p} onClose={onClose} onMade={(name) => { onClose(); go(personaPage(name)); }} />;
    case "compare": return <PickToCompare first={p.name} onClose={onClose} onCompare={go} />;
    default: return <RemovePersona p={p} onClose={onClose} onDone={(deleted) => { onClose(); if (deleted) onDeleted(); }} />;
  }
}
