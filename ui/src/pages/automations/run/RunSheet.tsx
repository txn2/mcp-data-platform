import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { again, AUTOMATIONS } from "@/api/automations/keys";
import { useFull, type FullAutomation } from "@/api/automations/one";
import { runAgain, startRun, useAgain, type AgainValues } from "@/api/automations/runs";
import type { NamedAutomation } from "@/api/automations/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { Loading, Note } from "@/components/ui/say";
import { SecretField } from "@/components/ui/secret-field";
import { Sheet } from "@/components/ui/sheet";
import { listed } from "@/lib/scheduleWords";
import { toast } from "@/lib/toast";
import { sayCount } from "@/lib/values";
import { hasDraft } from "../code/draft";
import { toRun, type Base } from "../routes";
import { quoted, titleOf, whyNot, type Navigate } from "../words";
import { ValueFields } from "./ValueFields";
import { asked, nameOf, startValues, toSend, type Values } from "./values";

// Starting a run: with new values, or once more with those of an earlier one (#3407, #3417).

export interface EarlierRun {
  id: string;
  /** "Dec 14, 7:00 AM" */
  when: string;
}

interface Props {
  automation: Pick<NamedAutomation, "id" | "name" | "display_name">;
  /** The run to repeat. */
  earlier?: EarlierRun;
  base: Base;
  onClose: () => void;
  onNavigate: Navigate;
  onStarted?: (run: string) => void;
  /** The page behind it shows the run and leads to it, so the message does not. */
  shown?: boolean;
}

/** Starts it, says so, and shows the way to the run. */
function useStart({ automation, earlier, base, onClose, onNavigate, onStarted, shown = Boolean(onStarted) }: Props) {
  const qc = useQueryClient();
  const work = useMutation({
    mutationFn: ({ values, event }: { values: Values; event: boolean }) => (earlier ? runAgain(automation.id, earlier.id, { values, ...(event && { with_event: true }) }) : startRun(automation.id, values)),
    onSuccess: (made) => {
      void again(qc, AUTOMATIONS);
      const run = made.run_id ?? made.id;
      onClose();
      if (run) onStarted?.(run);
      toast({ text: `${quoted(titleOf(automation), 40)} is running`, open: run && !shown ? { label: "Follow the run", run: () => onNavigate(toRun(automation.id, run, base)) } : undefined });
    },
  });
  return work;
}

const labels = (full: FullAutomation, names: string[] = []) => names.map((n) => quoted(nameOf(full.contract.params?.find((p) => p.name === n) ?? { name: n, type: "string" })));

/** What is different from the run that is repeated. */
function Differences({ full, was, when }: { full: FullAutomation; was: AgainValues; when: string }) {
  const [fresh, gone] = [labels(full, was.new), labels(full, was.gone)];
  const older = was.run_version !== undefined && was.version !== undefined && was.run_version !== was.version;
  return (
    <Note title={`These are the values of the run from ${when}`}>
      Change them if you like.
      {older && ` It runs version ${was.version}, the current version. The earlier run used version ${was.run_version}.`}
      {fresh.length > 0 && ` ${listed(fresh)} ${fresh.length === 1 ? "is" : "are"} new since then.`}
      {gone.length > 0 && ` ${listed(gone)} no longer ${gone.length === 1 ? "exists and is" : "exist and are"} left out.`}
    </Note>
  );
}

const SAME = { webhook: "event", data: "version of the file", project: "event of the project" };
const sayEvent = ({ kind, source }: NonNullable<AgainValues["event"]>) => `the same ${SAME[kind]}${source ? ` from ${quoted(source)}` : ""}`;

interface FormProps extends Props {
  full: FullAutomation;
  was?: AgainValues;
}

/** What is typed. Secrets of the earlier run are apart: they are typed again. */
function useRunForm({ full, was }: FormProps) {
  const { params } = full.contract;
  const secret = was?.enter ?? [];
  const [start] = useState(() => startValues(params, was?.values));
  const [values, setValues] = useState(start);
  const [secrets, setSecrets] = useState<Record<string, string>>({});
  const [event, setEvent] = useState(true);
  const open = params?.filter((p) => !secret.includes(p.name));
  return {
    open, values, setValues, secret, secrets, event, setEvent,
    typeSecret: (name: string, v: string | null) => setSecrets({ ...secrets, [name]: v ?? "" }),
    dirty: values !== start || Object.keys(secrets).length > 0,
    // What did not fit is said until it is changed.
    errors: Object.fromEntries((was?.wrong ?? []).map((w) => [w.name, values[w.name] === start[w.name] ? w.reason : ""])),
    sent: () => ({ values: { ...toSend(open, values), ...secrets }, event: event && was?.event !== undefined }),
  };
}

/** Changes that are not saved are not in a run, which surprises who just made them. */
function NotSaved({ full }: { full: FullAutomation }) {
  const { id, version } = full.contract;
  if (!hasDraft(id, full.source)) return null;
  return <Note title={`This runs version ${sayCount(version)}`}>Your changes are not saved and are not in it. To test them, use “Try…” in the part “Code”.</Note>;
}

/** The values that come from who is signed in are not asked for. */
function FromYou({ full }: { full: FullAutomation }) {
  const own = full.contract.params?.filter((p) => p.bind) ?? [];
  if (own.length === 0) return null;
  return <> {listed(own.map((p) => quoted(nameOf(p))))} {own.length === 1 ? "comes" : "come"} from your sign-in.</>;
}

function RunForm(props: FormProps) {
  const { full, was, automation, earlier, onClose } = props;
  const form = useRunForm(props);
  const work = useStart(props);
  return (
    <Sheet
      open
      onClose={onClose}
      title={earlier ? "Run again" : "Run"}
      about={titleOf(automation)}
      dirty={form.dirty}
      busy={work.isPending}
      onSubmit={() => work.mutate(form.sent())}
      failure={work.error && <Note tone="error" title="It did not start">{whyNot(work.error)}</Note>}
      footer={<><Button type="button" variant="outline" disabled={work.isPending} onClick={onClose}>Cancel</Button><Button type="submit" busy={work.isPending && "Starting…"}>Run now</Button></>}
    >
      <p>It runs once and can change data as usual.<FromYou full={full} /></p>
      <NotSaved full={full} />
      {was && earlier && full.contract.params?.length ? <Differences full={full} was={was} when={earlier.when} /> : null}
      {was?.event && <CheckField label={`Give it ${sayEvent(was.event)}`} value={form.event} onChange={form.setEvent} />}
      <ValueFields automation={automation.id} params={form.open} values={form.values} onChange={form.setValues} errors={form.errors} />
      {form.secret.map((name) => (
        <SecretField key={name} label={labels(full, [name])[0]!.slice(1, -1)} required stored={false} help="This value is secret and is not copied from the earlier run. Enter it again." value={form.secrets[name] ?? ""} onChange={(v) => form.typeSecret(name, v)} />
      ))}
    </Sheet>
  );
}

/** For an automation that asks for nothing. */
function RunQuestion(props: Props & { full: FullAutomation }) {
  const { automation, earlier, full, onClose } = props;
  const work = useStart(props);
  const start = async () => {
    const refused = await work.mutateAsync({ values: {}, event: false }).then(() => null, (err: unknown) => err);
    if (refused) throw new Error(`It did not start. ${whyNot(refused)}`);
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Run ${quoted(titleOf(automation), 80)} ${earlier ? "again" : "now"}?`}
      description={<><p>{earlier ? "It runs once more now." : "It runs once now."} It can change data as usual.</p><NotSaved full={full} /></>}
      confirmLabel={earlier ? "Run again" : "Run now"}
      busyLabel="Starting…"
      onConfirm={start}
    />
  );
}

function Plain({ title, about, onClose, children }: { title: string; about: string; onClose: () => void; children: React.ReactNode }) {
  return <Sheet open kind="small" title={title} about={about} dirty={false} onClose={onClose} footer={<Button type="button" variant="outline" onClick={onClose}>Close</Button>}>{children}</Sheet>;
}

const asksNothing = (full: FullAutomation, was?: AgainValues) => asked(full.contract.params).length === 0 && !was?.event && !was?.enter?.length;

export function RunSheet(props: Props) {
  const { automation, earlier, onClose } = props;
  const full = useFull(automation.id);
  const was = useAgain(automation.id, earlier?.id);
  const reads = earlier ? [full, was] : [full];
  const plain = { title: earlier ? "Run again" : "Run", about: titleOf(automation), onClose };
  if (reads.some((r) => r.isError)) {
    return <Plain {...plain}><Note tone="error" title="Its values could not be read">Nothing was started. <Button type="button" variant="link" className="px-0" onClick={() => reads.forEach((r) => void r.refetch())}>Try again</Button></Note></Plain>;
  }
  if (!full.data || reads.some((r) => !r.data)) return <Plain {...plain}><Loading label="Reading its values" /></Plain>;
  if (was.data?.refusal) return <Plain {...plain}><Note tone="warn" title="It cannot run again now">{was.data.refusal}</Note></Plain>;
  return asksNothing(full.data, was.data) ? <RunQuestion {...props} full={full.data} /> : <RunForm {...props} full={full.data} was={was.data} />;
}
