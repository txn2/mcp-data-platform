import { useRef, useState, type ReactNode } from "react";
import { CirclePause, Clock, Zap } from "lucide-react";

import { useChooseIntegration, useRunIntegration, useStopIntegration, type Integration, type IntegrationBinding } from "@/api/admin/hooks/integrations";
import { readSection, type SectionView } from "@/api/admin/hooks/settingSections";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { CodeBlock } from "@/components/ui/code";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { useFocusAfter } from "@/lib/boardFocus";
import { saySaveFailed } from "@/lib/detail";
import { toast } from "@/lib/toast";
import { plural, sayWhen } from "@/lib/values";
import { Opens } from "../section/go";
import { Named } from "../section/Named";
import { toAutomation, toRun } from "../section/places";
import { Section } from "../section/Section";
import { useListSection } from "../section/useListSection";
import { Addresses } from "./Addresses";
import { JOB, sayEvery, STANDING, standingOf, type Standing } from "./routing";
import { HowTo, OftenSheet, RoutingSheet } from "./RoutingSheets";

interface Listed {
  integrations: Integration[];
}

const routingOf = (view: SectionView<Partial<Listed>, object> | undefined) => view?.settings.integrations?.find((i) => i.operation === JOB);

/** Soon while it runs, and now and then otherwise: it runs by itself. */
const again = (view: SectionView<Partial<Listed>, object> | undefined) => (standingOf(routingOf(view)) === "running" ? 3000 : 30_000);

export function Integrations() {
  const s = useListSection<Partial<Listed>>("integrations", again);
  const routing = routingOf(s.view);
  return (
    <Section of={s} title="Integrations" about="Automations that keep your company’s other systems in sync with this portal.">
      {() => <Routing job={routing ?? { operation: JOB, label: "Site routing", items: [] }} version={s.versionOf(JOB)} still={s.still} />}
    </Section>
  );
}

/** Running it now, and not using it any more. */
function useActs(binding: IntegrationBinding | undefined, version: string | undefined) {
  const run = useRunIntegration(JOB);
  const stop = useStopIntegration(JOB);
  const choose = useChooseIntegration(JOB);
  const start = () => run.mutate(undefined, { onError: (err) => toast({ text: `The run could not be started. ${saySaveFailed(err)}` }) });
  const takeBack = async (was: IntegrationBinding) => {
    const now = await readSection<Listed, object>("integrations");
    await choose.mutateAsync({ choice: { script_id: was.script_id, interval_seconds: was.interval_seconds }, version: now.versions?.[JOB]?.version });
  };
  const leave = async () => {
    await stop.mutateAsync(version);
    toast({ text: "The automation was removed from site routing", undo: () => void takeBack(binding!).catch((err) => toast({ text: `The automation could not be removed. ${saySaveFailed(err)}` })) });
  };
  return { start, starting: run.isPending, leave };
}

const TITLE = <h2 tabIndex={-1} data-focus="title" className="text-base font-semibold outline-none">Site routing</h2>;

type Open = "choose" | "often" | "stop" | null;

function Routing({ job, version, still }: { job: Integration; version?: string; still: boolean }) {
  const box = useRef<HTMLDivElement>(null);
  const focus = useFocusAfter(box);
  const [open, setOpen] = useState<Open>(null);
  const { binding, items } = job;
  const acts = useActs(binding, version);
  const standing = standingOf(job);
  const close = () => {
    focus("choose", "title");
    setOpen(null);
  };
  const props = { binding, version, onClose: close, onDone: close };
  return (
    <div ref={box} className="grid grid-cols-[minmax(0,1fr)] gap-4">
      {binding ? (
        <Used job={job} binding={binding} buttons={!still && <><Main standing={standing} starting={acts.starting} onRun={acts.start} onChoose={() => setOpen("choose")} /><Menu onOpen={setOpen} /></>} />
      ) : (
        <Nobody count={items.length} choose={!still && <Button type="button" data-focus="choose" onClick={() => setOpen("choose")}>Choose automation</Button>} />
      )}
      {binding && <Addresses items={items} failed={standing === "failed"} />}
      {open === "choose" && <RoutingSheet {...props} name={job.script_name} addresses={items.length} />}
      {open === "often" && binding && <OftenSheet {...props} binding={binding} />}
      <Stopping open={open === "stop"} count={items.length} onClose={close} onStop={() => acts.leave().then(close)} />
    </div>
  );
}

const Stopping = ({ open, count, onClose, onStop }: { open: boolean; count: number; onClose: () => void; onStop: () => Promise<void> }) => (
  <ConfirmDialog
    open={open}
    onOpenChange={(yes) => { if (!yes) onClose(); }}
    title="Stop using this automation?"
    description={`You will have to set up new addresses yourself. Your network settings are kept, and ${count === 1 ? "1 address loses its status" : `${plural(count, "address", "addresses")} lose their status`} here. The automation is not deleted.`}
    confirmLabel="Stop using"
    cancelLabel="Cancel"
    destructive
    onConfirm={onStop}
  />
);

/** The automation that does the job, and how that goes. */
function Used({ job, binding, buttons }: { job: Integration; binding: IntegrationBinding; buttons: ReactNode }) {
  const standing = standingOf(job);
  return (
    <Card role="region" aria-label="Site routing" className="grid grid-cols-[minmax(0,1fr)] gap-4 p-3 md:p-4">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-x-2.5">{TITLE}<span role="status">{standing !== "none" && <Status {...STANDING[standing]} />}</span></div>
          <p className="text-xs text-muted-foreground">Sets up your network for each address of a site or application.</p>
        </div>
        <div className="flex gap-1.5">{buttons}</div>
      </div>
      {standing === "failed" && <Failure binding={binding} count={job.items.length} />}
      <Facts job={job} binding={binding} standing={standing} />
    </Card>
  );
}

function Main({ standing, starting, onRun, onChoose }: { standing: Standing; starting: boolean; onRun: () => void; onChoose: () => void }) {
  if (standing === "cannot") return <Button type="button" onClick={onChoose}>Choose version</Button>;
  const failed = standing === "failed";
  return <Button type="button" variant={failed ? "default" : "outline"} busy={(starting || standing === "running") && "Running…"} onClick={onRun}>{failed ? "Try again" : "Run now"}</Button>;
}

const Menu = ({ onOpen }: { onOpen: (what: Open) => void }) => (
  <ActionMenu
    label="More actions for Site routing"
    groups={[[
      { id: "choose", label: "Choose another automation", icon: Zap, onSelect: () => onOpen("choose") },
      { id: "often", label: "Change the schedule", icon: Clock, onSelect: () => onOpen("often") },
    ]]}
    destructive={[{ id: "stop", label: "Stop using it…", icon: CirclePause, onSelect: () => onOpen("stop") }]}
  />
);

/** No automation does it: what the job is, and what one has to contain. */
function Nobody({ count, choose }: { count: number; choose: ReactNode }) {
  const [how, setHow] = useState(false);
  return (
    <Card role="region" aria-label="Site routing" className="grid grid-cols-[minmax(0,1fr)] gap-3 p-3 md:p-4">
      {TITLE}
      <p>Each site and application has a web address that your network, such as a proxy, must send to this portal. An automation can set this up for each new address.</p>
      <p>No automation is set up. {count ? `${plural(count, "address has", "addresses have")} to be set up manually.` : "There are no sites yet."}</p>
      <div className="flex flex-wrap items-center gap-2">
        {choose}
        <Button type="button" variant="link" aria-expanded={how} onClick={() => setHow(!how)}>{how ? "Hide requirements" : "Show requirements for the automation"}</Button>
      </div>
      {how && <HowTo />}
    </Card>
  );
}

function Failure({ binding: b, count }: { binding: IntegrationBinding; count: number }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <p>It failed {b.last_finished_at ? <When at={b.last_finished_at} /> : "last time"}, so {count === 1 ? "the address is" : `all ${plural(count, "address", "addresses")} are`} marked as failed. Existing network settings are kept. The automation runs again {sayEvery(b.interval_seconds)}.</p>
      {b.last_error && <CodeBlock title="Error message" text={b.last_error} />}
      <p className="text-xs text-muted-foreground">Only administrators see this message. Site owners see that the site routing automation failed, and when.</p>
    </div>
  );
}

function Facts({ job, binding: b, standing }: { job: Integration; binding: IntegrationBinding; standing: Standing }) {
  const rows: [string, ReactNode][] = [
    ["Automation", (
      <>
        <Opens to={toAutomation(b.script_id)}>{job.script_name || "The automation"}</Opens>
        {job.running_version ? <p className="text-xs text-muted-foreground">Version {job.running_version}{job.approved_by && <>, with the access of <Named email={job.approved_by} /></>}</p> : <p className="text-destructive">No version is approved. Addresses are not updated until you choose a version.</p>}
      </>
    )],
    ["Schedule", `When an address is added, changed or removed, and ${sayEvery(b.interval_seconds)}`],
    ["Last run", <LastRun key="last" b={b} standing={standing} />],
  ];
  return (
    <dl className="grid gap-x-6 gap-y-3 md:grid-cols-3">
      {rows.map(([label, value]) => <div key={label} className="min-w-0 wrap-anywhere"><dt className="text-xs text-muted-foreground">{label}</dt><dd>{value}</dd></div>)}
    </dl>
  );
}

const WHY = { change: "Started by an address change.", timer: "Started on schedule." };

function LastRun({ b, standing }: { b: IntegrationBinding; standing: Standing }) {
  if (standing === "running") return "Running";
  if (!b.last_finished_at) return "Not run yet";
  return (
    <>
      {b.last_run_id ? <Opens to={toRun(b.script_id, b.last_run_id)}>{sayWhen(new Date(b.last_finished_at))}</Opens> : <When at={b.last_finished_at} />}
      <p className="text-xs text-muted-foreground">{b.last_status === "failed" && "Failed. "}{b.last_reason && WHY[b.last_reason]}</p>
    </>
  );
}
