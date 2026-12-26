import { useMemo } from "react";
import { Workflow } from "lucide-react";

import { useNewestReleases } from "@/api/applications/moves";
import { useAppDiagram, type AppDiagram } from "@/api/applications/parts";
import type { Finding, Release } from "@/api/applications/types";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { CheckField } from "@/components/ui/choice-field";
import { Diagram } from "@/components/ui/diagram";
import { Say } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { plural } from "@/lib/values";
import type { AppPage } from "../page/asks";
import { PartsView } from "../parts/PartsView";
import { useQueryPart } from "../parts/useQueryPart";
import { namedAutomations, sentence } from "../words";
import { factsOf, HEADS, nodePath, sayDifferent } from "./appFacts";

const NEWEST = "latest";
const OFFERED = 100;
const NOTE = 60;
const LINES = "A solid line shows what an item uses: a site calls an automation, and an automation reads or writes a table. The arrow points to what is used, not where the data goes. A dashed line means that one item starts another.";
const WORDS = { from: "Used or started by", to: "Uses or starts", start: "Nothing in this application uses it.", end: "It uses nothing else in this application." };

const cut = (text: string) => (text.length > NOTE ? `${text.slice(0, NOTE - 1)}…` : text);

function ReleaseSelect({ label, value, releases, newest, onChange }: { label: string; value: string; releases: Release[]; newest?: boolean; onChange: (value: string) => void }) {
  const known = value === NEWEST || releases.some((r) => String(r.number) === value);
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger aria-label={label} className="w-fit max-w-full"><SelectValue>{value === NEWEST ? "Newest versions" : `${newest ? "Release " : ""}${value}`}</SelectValue></SelectTrigger>
      <SelectContent>
        {newest && <SelectItem value={NEWEST}>Newest versions, also what is not released</SelectItem>}
        {!known && <SelectItem value={value}>Release {value}</SelectItem>}
        {releases.map((r) => <SelectItem key={r.number} value={String(r.number)}>Release {r.number}{r.note ? `, ${cut(r.note)}` : ""}</SelectItem>)}
      </SelectContent>
    </Select>
  );
}

/** What is wrong, each with the way to its place in the drawing. */
function Problems({ findings, onShow, onOpen }: { findings: Finding[]; onShow: (node: string) => void; onOpen: (path: string) => void }) {
  if (findings.length === 0) return null;
  return (
    <section aria-label="Problems">
      <h3 className="font-semibold">{plural(findings.length, "problem")}</h3>
      <ul className="divide-y">
        {findings.map((f) => (
          <li key={`${f.node}${f.message}`} className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-2">
            <span className="min-w-0 flex-[1_1_16rem] wrap-anywhere">{f.blocks && <b>Fix this before the next release. </b>}{sentence(f.message)}</span>
            <span className="flex flex-wrap gap-x-3">
              {namedAutomations(f).map(({ path, label }) => <Button key={path} type="button" variant="link" className="px-1" onClick={() => onOpen(path)}>Open “{label}”</Button>)}
              {f.node && <Button type="button" variant="link" className="px-1" onClick={() => onShow(f.node!)}>Show it</Button>}
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}

/** What is drawn, from the address: a version, the release it is compared with, and the item that is chosen. */
function useDrawn(currentPath: string, page: AppPage) {
  const [query, put] = useQueryPart(currentPath, page.go);
  const last = page.detail.current_release?.number;
  const version = /^\d+$/.test(query.get("version") ?? "") ? query.get("version")! : NEWEST;
  const compare = query.get("compare") ?? "";
  return { version, compare: last ? compare : "", show: query.get("show") ?? undefined, last, put };
}

type Drawn = ReturnType<typeof useDrawn>;

/** Which version is drawn, and what it is compared with. */
function Versions({ app, drawn: { version, compare, last, put }, data, onOpen }: { app: string; drawn: Drawn; data?: AppDiagram; onOpen: (path: string) => void }) {
  const releases = useNewestReleases(app, OFFERED, last !== undefined).data?.items ?? [];
  return (
    <Card>
      <CardContent className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
          <ReleaseSelect label="Version shown" newest value={version} releases={releases} onChange={(v) => put({ version: v === NEWEST ? "" : v, show: "" })} />
          <CheckField label="Show changes since release" value={compare !== ""} onChange={(on) => put({ compare: on ? String(last) : "" })} reason={last ? undefined : "Nothing is released yet, so there is nothing to compare with."} />
          {last !== undefined && <ReleaseSelect label="Release to compare with" value={compare || String(last)} releases={releases} onChange={(v) => put({ compare: v })} />}
        </div>
        {data?.compared_with && <p role="status">{sayDifferent(data)}</p>}
        <Problems findings={data?.findings ?? []} onShow={(node) => put({ show: node })} onOpen={onOpen} />
      </CardContent>
    </Card>
  );
}

/** The parts of the application, drawn with what links them (#3374). */
export function DiagramTab({ currentPath, ...page }: AppPage & { currentPath: string }) {
  const drawn = useDrawn(currentPath, page);
  const { version, compare, show } = drawn;
  const { data, isPending, isError, refetch } = useAppDiagram(page.id, version, compare || undefined);
  const facts = useMemo(() => (data ? factsOf(data) : { nodes: [], edges: [] }), [data]);
  const parts = page.detail.parts.length;
  if (parts === 0 || (data && facts.nodes.length < 2)) {
    return (
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
        <PartsView {...page} view="diagram" />
        <Say icon={Workflow} title="Nothing to draw yet">The diagram shows which tables and connections the automations use. This application has {parts ? "one part, and it uses nothing else" : "no parts yet"}.</Say>
      </div>
    );
  }
  const pathOf = (id: string) => nodePath(id, data, page.admin);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
      <PartsView {...page} view="diagram" />
      <Versions app={page.id} drawn={drawn} data={data} onOpen={page.go} />
      <Diagram
        // The drawing keeps the item that is chosen, so another one starts it again.
        key={show ?? ""}
        title={version === NEWEST ? "All parts and what they use" : `Release ${version}`}
        data={facts}
        heads={HEADS}
        noun={["item", "items"]}
        words={WORDS}
        none="This application has no parts yet."
        lines={LINES}
        loading={isPending}
        failed={isError && !data}
        onRetry={() => void refetch()}
        start={show}
        canOpen={(n) => pathOf(n.id) !== ""}
        onOpen={(n) => page.go(pathOf(n.id))}
      />
    </div>
  );
}
