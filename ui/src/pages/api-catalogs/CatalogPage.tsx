import { useState } from "react";
import { Copy, CopyPlus, Link, List, Pencil, Trash2 } from "lucide-react";

import { useCatalog, type OneCatalog } from "@/api/admin/hooks/apiCatalogs";
import { useSystemInfo } from "@/api/admin/hooks";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { DetailPage, type DetailTab, type Gone } from "@/components/ui/detail";
import type { Need } from "@/components/ui/detail-parts";
import { Note } from "@/components/ui/say";
import { copyLink, copyText } from "@/lib/copyLink";
import { usePlaceName } from "@/lib/goBack";
import { inBase } from "@/lib/inApp";
import { CopyCatalog, EditCatalog, MoveConnections } from "./ChangeCatalog";
import { DeleteCatalog } from "./DeleteCatalog";
import { DescriptionsTab } from "./DescriptionsTab";
import { AboutDescription } from "./descriptionFacts";
import { KnowledgeTab } from "./KnowledgeTab";
import { KnowledgeFacts } from "./knowledgeFacts";
import { AboutCatalog, Overview } from "./Overview";
import { descriptionPage, fullName, operationsPage, PAGE, pageOf, STATES } from "./words";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;
export type CatalogDoing = "edit" | "copy" | "move" | "delete" | null;

interface Props {
  id: string;
  /** "descriptions" or "knowledge". The overview has none. */
  part?: string;
  /** The description that is open in "descriptions". */
  description?: string;
  onNavigate: Navigate;
}

const OVERVIEW = "overview";

const PORTAL = <Note title="This is a built-in catalog.">It is updated every time the portal starts and cannot be changed. You can copy it to a new version.</Note>;
const IN_FILE = <Note title="The settings of this server are in its configuration file.">Catalogs are read-only here.</Note>;

function goneOf(error: Error | null, deleted: boolean): Gone | undefined {
  if (deleted || (error as { status?: number } | null)?.status === 404) return { kind: "deleted" };
  return undefined;
}

/** A change that waits asks for a decision wherever the reader is on the page. */
function needsOf(catalog: OneCatalog, part: string, go: Navigate): Need[] {
  if (part === "descriptions" && catalog.api_descriptions.length === 1) return [];
  return catalog.api_descriptions.filter((d) => d.waiting).map((d) => ({
    id: d.name,
    title: `The description “${d.title}” changed.`,
    text: "Connections use the old description until you decide.",
    act: "View changes",
    onAct: () => go(catalog.api_descriptions.length === 1 ? pageOf(catalog.id, "descriptions") : descriptionPage(catalog.id, d.name)),
  }));
}

function Actions({ catalog: c, canChange, canCopy, onDo, go }: { catalog: OneCatalog; canChange: boolean; canCopy: boolean; onDo: (what: CatalogDoing) => void; go: Navigate }) {
  return (
    <>
      {canChange && <Button type="button" variant="outline" onClick={() => onDo("edit")}><Pencil aria-hidden />Edit</Button>}
      <ActionMenu
        label="More actions"
        groups={[
          [
            { id: "id", label: "Copy ID", hint: c.id.slice(0, 40), icon: Copy, onSelect: () => copyText(c.id, "The ID") },
            { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(pageOf(c.id))) },
            { id: "operations", label: "View operations", hint: "Opens the APIs page", icon: List, onSelect: () => go(operationsPage(c.id)) },
          ],
          canCopy ? [{ id: "copy", label: "Copy to a new version…", icon: CopyPlus, onSelect: () => onDo("copy") }] : [],
        ]}
        destructive={canChange ? [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => onDo("delete") }] : undefined}
      />
    </>
  );
}

/** One catalog: what it holds, who uses it, and the knowledge of its vendor (#3457 to #3459). */
export function CatalogPage({ id, part = OVERVIEW, description, onNavigate }: Props) {
  const { data: c, error, refetch } = useCatalog(id);
  const [deleted, setDeleted] = useState(false);
  usePlaceName(c ? fullName(c) : id);
  const frame = { crumbs: [{ label: "API catalogs", onOpen: () => onNavigate(PAGE) }], name: c?.name ?? "API catalog", word: "catalog" };
  const gone = goneOf(c ? null : error, deleted);
  if (gone) return <DetailPage {...frame} gone={gone} />;
  if (!c) return <DetailPage {...frame} load={error ? "failed" : "loading"} onAgain={() => void refetch()} />;

  return <Shown catalog={c} part={part} description={description} frame={frame} onNavigate={onNavigate} onDeleted={() => setDeleted(true)} />;
}

type ShownProps = Pick<Props, "description" | "onNavigate"> & { catalog: OneCatalog; part: string; frame: { crumbs: { label: string; onOpen: () => void }[]; name: string; word: string }; onDeleted: () => void };

function Shown({ catalog: c, part, description, frame, onNavigate, onDeleted }: ShownProps) {
  const { data: system } = useSystemInfo();
  const [doing, setDoing] = useState<CatalogDoing>(null);
  const mutable = system?.config_mode !== "file";
  const canChange = mutable && !c.portal;
  const tabs: DetailTab[] = [
    { id: OVERVIEW, label: "Overview", content: <Overview catalog={c} canChange={canChange} go={onNavigate} onMove={() => setDoing("move")} /> },
    { id: "descriptions", label: "API descriptions", count: c.descriptions, content: <DescriptionsTab catalog={c} canChange={canChange} open={description} go={onNavigate} /> },
    { id: "knowledge", label: "Knowledge", content: <KnowledgeTab catalog={c} canChange={canChange} go={onNavigate} /> },
  ];
  return (
    <>
      <DetailPage
        {...frame}
        status={{ word: [STATES[c.state].word, c.version && `Version ${c.version}`].filter(Boolean).join(" · "), tone: STATES[c.state].tone }}
        actions={<Actions catalog={c} canChange={canChange} canCopy={mutable} onDo={setDoing} go={onNavigate} />}
        needs={needsOf(c, part, onNavigate)}
        notice={c.portal ? PORTAL : !mutable && IN_FILE}
        facts={factsOf(c, part, canChange, onNavigate)}
        tabs={tabs}
        tab={part}
        onTab={(tab) => onNavigate(pageOf(c.id, tab === OVERVIEW ? "" : tab))}
      />
      <Doing catalog={c} doing={doing} onDo={setDoing} go={onNavigate} onDeleted={onDeleted} />
    </>
  );
}

/** The sheet or the question that is open. */
function Doing({ catalog: c, doing, onDo, go, onDeleted }: { catalog: OneCatalog; doing: CatalogDoing; onDo: (doing: CatalogDoing) => void; go: Navigate; onDeleted: () => void }) {
  const close = () => onDo(null);
  const first = c.versions.length
    ? { say: ["Move the connection to another version first", "Move the connections to another version first"] as [string, string], label: "Move connections…", onPress: () => onDo("move") }
    : { say: ["Choose another catalog in this connection first", "Choose another catalog in these connections first"] as [string, string], label: "Open Connections", onPress: () => go(`/admin/connections?q=${encodeURIComponent(c.connections[0]?.name ?? "")}`) };
  switch (doing) {
    case "edit": return <EditCatalog catalog={c} onClose={close} />;
    case "copy": return <CopyCatalog catalog={c} onClose={close} onOpen={(other) => go(pageOf(other))} />;
    case "move": return <MoveConnections catalog={c} onClose={close} />;
    case "delete": return <DeleteCatalog catalog={c} onClose={close} onDeleted={onDeleted} first={first} />;
    default: return null;
  }
}

/** What stands beside each part. */
function factsOf(c: OneCatalog, part: string, canChange: boolean, go: Navigate) {
  if (part === "knowledge") return <KnowledgeFacts catalog={c} canChange={canChange} go={go} />;
  const only = c.api_descriptions.length === 1 ? c.api_descriptions[0] : undefined;
  if (part === "descriptions") return only && <AboutDescription catalog={c} description={only} canChange={canChange} go={go} />;
  return <AboutCatalog catalog={c} go={go} />;
}

