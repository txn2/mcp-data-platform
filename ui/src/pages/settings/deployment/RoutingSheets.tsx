import { useState } from "react";
import { Zap } from "lucide-react";

import { newerVersion, useCandidates, useChooseIntegration, type Candidate, type IntegrationBinding, type NewerVersion } from "@/api/admin/hooks/integrations";
import { useScriptVersionDetail } from "@/api/admin/hooks/scripts";
import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { CodeBlock, CopyLine } from "@/components/ui/code";
import { CompareCode } from "@/components/ui/compare";
import { PickOneField } from "@/components/ui/picker";
import { DurationField } from "@/components/ui/quantity-field";
import { LoadingRows, Note, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { When } from "@/components/ui/values";
import { sayPerson } from "@/lib/person";
import type { PickSource } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { useDebounced } from "@/lib/useDebounced";
import { plural } from "@/lib/values";
import { Named } from "../section/Named";
import { GoTo } from "../section/go";
import { PLACES } from "../section/places";
import { useEntrySave } from "../section/useEntrySave";
import { EXAMPLE, JOB, LEAST_SECONDS, MOST_SECONDS, needsApproval, sayEvery, USUAL_SECONDS } from "./routing";

const TIMES = ["m", "h"] as ("m" | "h")[];
const limits = { required: true, units: TIMES, min: LEAST_SECONDS, max: MOST_SECONDS, example: "15 minutes" };
const PAUSE_MS = 250;

interface Props {
  binding?: IntegrationBinding;
  version?: string;
  onClose: () => void;
  onDone: () => void;
}

/** What an automation has to contain to be chosen. */
export function HowTo() {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <p>The first line marks the automation for site routing. <code className="font-mono text-code">route</code> gets the addresses, and returns “ready”, “failed” or, while an address is not ready yet, “pending” for each, with a short message that owners of the site can read.</p>
      <CopyLine title="Example" text={EXAMPLE} />
      <div><GoTo to={PLACES.automations} variant="outline">Open Automations</GoTo></div>
    </div>
  );
}

function useAutomations() {
  const [text, setText] = useState("");
  const { data, isError, refetch } = useCandidates(JOB, useDebounced(text.trim(), PAUSE_MS));
  const source: PickSource = {
    word: ["automation", "automations"],
    placeholder: "Search automations",
    hint: "Only automations written for site routing can be selected.",
    loading: !data && !isError,
    failed: isError,
    onRetry: () => void refetch(),
    onSearch: setText,
    items: data && [
      ...data.scripts.map((c) => ({ id: c.id, name: c.name, detail: `${sayPerson("", c.owner_email)}, version ${c.version}`, icon: Zap })),
      ...(data.not_fitting ?? []).map((c) => ({ id: c.id, name: c.name, detail: sayPerson("", c.owner_email), icon: Zap, reason: c.reason.replace(/\.$/, "") })),
    ],
  };
  return { source, found: data?.scripts, none: text === "" && data?.scripts.length === 0 };
}

/** Said until the newer version is approved too. */
const sayNewer = (n: NewerVersion | null, agreed: boolean) => n && !agreed && `Nothing was changed. Version ${n.latest_version} was saved after version ${n.version}, which you reviewed. Review the new version first.`;

/** What was picked, and the version of it whose code was read and approved. */
function useChoice(binding: IntegrationBinding | undefined) {
  const id = binding?.script_id ?? null;
  const [start] = useState({ id, every: binding?.interval_seconds ?? USUAL_SECONDS });
  const [picked, setPicked] = useState<{ id: string | null; automation?: Candidate }>({ id });
  const [every, setEvery] = useState<number | null>(start.every);
  const [agreed, setAgreed] = useState<number | null>(null);
  const [newer, setNewer] = useState<NewerVersion | null>(null);
  const { source, found, none } = useAutomations();
  const automation = picked.automation ?? found?.find((c) => c.id === picked.id);
  const approve = needsApproval(automation);
  const pick = (next: string | null) => {
    setPicked({ id: next, automation: found?.find((c) => c.id === next) });
    setAgreed(null);
    setNewer(null);
  };
  /** Goes on to the version that was saved meanwhile. It is not approved by the word given for the one before. */
  const goOn = (a: Candidate, to: NewerVersion) => {
    setPicked({ id: a.id, automation: { ...a, version: to.latest_version } });
    setAgreed(null);
    setNewer(to);
  };
  return { source, none, id: picked.id, pick, automation, approve, goOn, newer, every, setEvery, agreed: agreed !== null && agreed === automation?.version, setAgreed, dirty: picked.id !== start.id || every !== start.every };
}

const withHowMany = (addresses: number) => (addresses === 0 ? "no addresses yet" : addresses === 1 ? "1 address" : `all ${plural(addresses, "address", "addresses")}`);

/** Saves the choice. A version saved while its forerunner was read is shown, and not approved. */
function useSend(c: ReturnType<typeof useChoice>, version: string, onDone: () => void) {
  const put = useChooseIntegration(JOB);
  const { save, busy, failure } = useEntrySave();
  const send = async (a: Candidate, every: number) => {
    const choice = { script_id: a.id, interval_seconds: every, ...(c.approve ? { approve: true, version: a.version } : {}) };
    const saved = await save({ section: "integrations", entry: JOB, version, taken: "" }, async (v) => {
      try {
        return await put.mutateAsync({ choice, version: v });
      } catch (err) {
        const to = newerVersion(err);
        if (!to) throw err;
        c.goOn(a, to);
        return undefined;
      }
    });
    if (!saved) return;
    toast({ text: `${a.name} now sets up the addresses` });
    onDone();
  };
  return { send, busy, failure };
}

/** Which automation does the job. Code that nobody has approved is read here first. */
export function RoutingSheet({ binding, version = "0", name, addresses, onClose, onDone }: Props & { /** The automation that does it now. */ name?: string; addresses: number }) {
  const c = useChoice(binding);
  const { automation, approve } = c;
  const { send, busy, failure } = useSend(c, version, onDone);
  const same = { open: true, kind: "side" as const, onClose, title: "Site routing", about: "The automation that sets up each address" };
  if (c.none) {
    return (
      <Sheet {...same} dirty={false} footer={<Button type="button" variant="outline" onClick={onClose}>Close</Button>}>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-4"><Note><b>No automation for site routing yet.</b> Create one that contains these lines.</Note><HowTo /></div>
      </Sheet>
    );
  }
  return (
    <Sheet
      {...same}
      dirty={c.dirty}
      busy={busy}
      failure={failure || sayNewer(c.newer, c.agreed)}
      onSubmit={() => automation && void send(automation, c.every!)}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Saving…"}>Use automation</Button></>}
    >
      <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
        <PickOneField label="Automation" required missing="Choose an automation." source={c.source} known={binding && [{ id: binding.script_id, name: name || "The current automation", icon: Zap }]} value={c.id} onChange={c.pick} />
        {automation && approve && <Approve key={automation.version} automation={automation} newer={c.newer} agreed={c.agreed} onAgree={(yes) => c.setAgreed(yes ? automation.version : null)} />}
        <DurationField {...limits} label="Run at least every" value={c.every} onChange={c.setEvery} help="The automation also runs when an address is added, changed or removed. Regular runs repair manual changes in your network." />
        <p className="text-muted-foreground">It starts immediately, with {withHowMany(addresses)}.</p>
      </div>
    </Sheet>
  );
}

interface ApproveProps {
  automation: Candidate;
  /** Set when this version was saved while the one before it was read. */
  newer: NewerVersion | null;
  agreed: boolean;
  onAgree: (yes: boolean) => void;
}

/** The code to approve, and that of the version read before it when there is a newer one. */
function useCode(id: string, version: number, read: number | null) {
  const now = useScriptVersionDetail(id, version);
  const before = useScriptVersionDetail(id, read);
  const asked = read === null ? [now] : [now, before];
  return {
    code: now.data?.version.source ?? "",
    before: before.data?.version.source ?? "",
    failed: asked.some((q) => q.isError),
    ready: asked.every((q) => q.data !== undefined),
    again: () => asked.filter((q) => q.isError).forEach((q) => void q.refetch()),
  };
}

/** The code that would run with the reader's own access, and their word that they have read it. */
function Approve({ automation: a, newer, agreed, onAgree }: ApproveProps) {
  const { code, before, failed, ready, again } = useCode(a.id, a.version, newer && newer.version);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <div>
        <h3 className="font-semibold">Version {a.version} is not approved yet</h3>
        <p className="text-xs text-muted-foreground">{newer ? <Since newer={newer} /> : sayRead(a)}</p>
      </div>
      {failed && <NotLoaded what="Code" onRetry={again} small />}
      {!failed && !ready && <LoadingRows rows={4} />}
      {ready && newer && <CompareCode title={`Changes in version ${a.version}`} before={before} after={code} none={`The code is the same as in version ${newer.version}.`} />}
      {ready && <CodeBlock title={`Code of version ${a.version}`} language="Python" text={code} />}
      <CheckField label="Approve this version" needed="Approve this version, or choose another automation." reason={ready ? undefined : "The code has not been reviewed yet."} help="The automation runs with your access and can read and change everything you can." value={agreed} onChange={onAgree} />
    </div>
  );
}

const sayRead = (a: Candidate) => (a.running_version ? `Version ${a.running_version} is approved. Review the changes.` : "Review the code before you approve it.");

function Since({ newer: n }: { newer: NewerVersion }) {
  return <>{n.changed_by ? <Named email={n.changed_by} /> : "Someone"} saved it {n.changed_at ? <When at={n.changed_at} /> : "a moment ago"}, after you reviewed version {n.version}.</>;
}

/** How often it runs, without choosing it again. */
export function OftenSheet({ binding, version, onClose, onDone }: Props & { binding: IntegrationBinding }) {
  const [every, setEvery] = useState<number | null>(binding.interval_seconds);
  const put = useChooseIntegration(JOB);
  const { save, busy, failure } = useEntrySave();
  const submit = async () => {
    const saved = await save({ section: "integrations", entry: JOB, version: version ?? "0", taken: "" }, (v) => put.mutateAsync({ choice: { script_id: binding.script_id, interval_seconds: every! }, version: v }));
    if (!saved) return;
    toast({ text: `Now runs ${sayEvery(every!)}` });
    onDone();
  };
  return (
    <Sheet open kind="small" onClose={onClose} title="Schedule" dirty={every !== binding.interval_seconds} busy={busy} failure={failure} onSubmit={() => void submit()} footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Saving…"}>Save</Button></>}>
      <DurationField {...limits} label="Run at least every" value={every} onChange={setEvery} help="From 1 minute to 24 hours. The automation also runs when an address is added, changed or removed." />
    </Sheet>
  );
}
