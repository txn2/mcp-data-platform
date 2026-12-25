import { useState, type ReactNode } from "react";
import { useQueries } from "@tanstack/react-query";

import { addHandler, handlersQuery, readHandler, saveHandler, type OfHandler } from "@/api/automations/of";
import { fullQuery } from "@/api/automations/one";
import { removeSchedule, useHandlerWork, usePreview } from "@/api/automations/schedules";
import { toastWithUndo } from "@/api/changes";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { Button } from "@/components/ui/button";
import { ListField, RadioField } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { ScheduleField } from "@/components/ui/schedule-field";
import { Sheet } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import type { PickItem } from "@/lib/picker";
import { dayNumber } from "@/lib/scheduleCron";
import { useHere } from "@/lib/scheduleHere";
import { dayText, listed, timeOf } from "@/lib/scheduleWords";
import { plural, sayCount } from "@/lib/values";
import { ZoneField } from "../parts/ZoneField";
import { ValueFields } from "../run/ValueFields";
import { quoted, titleOf, whyNot } from "../words";
import { backTo, differencesOf, lastDayProblem, quotedName, settingsOf, startOf, useCandidates, whyNever, type About, type Draft, type Of } from "./scheduleDraft";
import { dayAndTime } from "./scheduleText";

/** Who else starts at the same minute, so that they may slow each other down. */
function Others({ draft, except }: { draft: Draft; except?: string }) {
  const { data } = usePreview({ cron: draft.cron, timezone: draft.zone, ends_on: draft.ending === "after" ? draft.ends : "", except });
  const here = useHere();
  const [first] = data?.runs ?? [];
  if (!first || !data?.also_total) return null;
  const { also = [], also_total: total } = data;
  const more = total - also.length;
  const at = new Date(first).getTime();
  const when = `${dayText(dayNumber(at, here.zone), here).split(",")[0]} at ${timeOf(at, here.zone)}`;
  return <Note>{plural(total, "other automation")} also {total === 1 ? "starts" : "start"} on {when}: {listed([...also.map((a) => quoted(a, 40)), ...(more > 0 ? [`${sayCount(more)} more`] : [])])}. Choose another minute if they slow each other down.</Note>;
}

interface FieldsProps {
  about: About;
  draft: Draft;
  set: (change: Partial<Draft>) => void;
  except?: string;
}

function EndsField({ draft, set }: Pick<FieldsProps, "draft" | "set">) {
  return (
    <RadioField
      label="Ends"
      required
      value={draft.ending}
      onChange={(ending) => set({ ending })}
      options={[{ value: "never", label: "Never" }, { value: "after", label: "After a day" }]}
      under={{ after: <DateField label="Last day" required value={draft.ends} onChange={(ends) => set({ ends })} check={(day) => lastDayProblem(day, draft)} /> }}
    />
  );
}

function OffNote({ about: { full, of } }: { about: About }) {
  const cannot = of.handlers.find((h) => h.cannot_run)?.cannot_run;
  if (!full.contract.enabled) return <Note tone="warn">The automation is turned off. You can save the schedule. It starts the automation when it is on again.</Note>;
  return cannot ? <Note tone="warn">The automation cannot run: {cannot} You can save the schedule. It starts the automation when it can run again.</Note> : null;
}

function Fields({ about, draft, set, except }: FieldsProps) {
  const { full, of } = about;
  const { params } = full.contract;
  const asks = params?.some((p) => !p.bind);
  return (
    <>
      <OffNote about={about} />
      <ScheduleField value={draft.cron} onChange={(cron) => set({ cron })} zone={draft.zone} zoneField={<ZoneField value={draft.zone} onChange={(zone) => set({ zone })} />} ends={draft.ending === "after" ? draft.ends : undefined} off={!full.contract.enabled} lastDay />
      <Others draft={draft} except={except} />
      {of.environments.length > 0 && (
        <ListField
          label="Environment"
          required
          help="It runs the version of this environment, with its connections and secrets."
          value={draft.environment || null}
          onChange={(environment) => set({ environment })}
          options={of.environments.map((e) => ({ value: e, label: e }))}
        />
      )}
      <EndsField draft={draft} set={set} />
      {asks && (
        <section className="grid grid-cols-[minmax(0,1fr)] gap-4">
          <div>
            <h3 className="text-base font-semibold">Values for each run</h3>
            <p className="text-xs text-muted-foreground">Every run of this schedule uses these values.</p>
          </div>
          <ValueFields automation={full.contract.id} params={params} values={draft.values} onChange={(values) => set({ values })} scheduled />
        </section>
      )}
    </>
  );
}

interface FormProps {
  about: About;
  /** The schedule that is changed. */
  now?: OfHandler;
  picker?: ReactNode;
  onClose: () => void;
}

const NEW = { version: "" } as OfHandler;

/** Saves it, says so, and offers the way back. */
function useSave({ about, now, onClose }: FormProps, setDraft: (d: Draft) => void) {
  const work = useHandlerWork<unknown>();
  const here = useHere();
  const [failure, setFailure] = useState("");
  const first = useSavedFirst<OfHandler>({ start: now ?? NEW, read: () => readHandler(now!.handler), differ: differencesOf(about.full.contract.params), onTheirs: (theirs) => setDraft(startOf(about, theirs)) });
  const saved = ({ handler, version, next_run_at: next }: OfHandler) => {
    const when = next ? `. ${now ? "Next" : "First"} run: ${dayAndTime(new Date(next).getTime(), here)}` : "";
    const back = now ? () => saveHandler(handler, version, backTo(first.based)) : () => removeSchedule(handler);
    toastWithUndo(now ? `The schedule of ${quotedName(about)} is changed${when}` : `Schedule added to ${quotedName(about)}${when}`, () => work.mutateAsync(back), () => undefined);
    onClose();
  };
  const save = (draft: Draft) => {
    const settings = settingsOf(draft, about);
    setFailure("");
    work.mutate(() => (now ? saveHandler(now.handler, first.based.version, settings) : addHandler(about.full.contract.id, { kind: "schedule", ...settings })), {
      onSuccess: (done) => saved(done as OfHandler),
      onError: async (err) => { if (!(await first.caught(err))) setFailure(whyNot(err)); },
    });
  };
  return { save, busy: work.isPending, failure, clash: first.note };
}

const wordsOf = (changing: boolean, busy: boolean) => ({ title: changing ? "Change the schedule" : "New schedule", send: changing ? "Save" : "Add schedule", busy: busy && (changing ? "Saving…" : "Adding…"), failed: `The schedule was not ${changing ? "saved" : "added"}` });

function ScheduleForm(props: FormProps) {
  const { about, now, picker, onClose } = props;
  const [start] = useState(() => startOf(about, now));
  const [draft, setDraft] = useState(start);
  const { save, busy, failure, clash } = useSave(props, setDraft);
  const words = wordsOf(Boolean(now), busy);
  const never = now ? "" : whyNever(about);
  return (
    <Sheet
      open
      wide
      onClose={onClose}
      title={words.title}
      about={picker ? undefined : titleOf(about.full.contract)}
      dirty={draft !== start}
      busy={busy}
      onSubmit={() => draft.cron && !never && save(draft)}
      failure={clash || (failure && <Note tone="error" title={words.failed}>{failure}</Note>)}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={onClose}>Cancel</Button>{!never && <Button type="submit" busy={words.busy}>{words.send}</Button>}</>}
    >
      {picker}
      {never ? <Note tone="warn" title="This automation cannot run on a schedule">{never}</Note> : <Fields about={about} draft={draft} set={(change) => setDraft((was) => ({ ...was, ...change }))} except={now?.handler} />}
    </Sheet>
  );
}

/** The sheet before its fields can be shown. */
function Waiting({ title, onClose, picker, failed, onRetry }: { title: string; onClose: () => void; picker?: ReactNode; failed?: boolean; onRetry: () => void }) {
  return (
    <Sheet open wide onClose={onClose} title={title} dirty={false} footer={<Button type="button" variant="outline" onClick={onClose}>Cancel</Button>}>
      {picker}
      {failed && <Note tone="error" title="The schedule could not be read">Nothing was changed. <Button type="button" variant="link" className="px-0" onClick={onRetry}>Try again</Button></Note>}
      {!failed && !picker && <div aria-busy className="grid gap-3"><Skeleton className="h-field w-3/4" /><Skeleton className="h-40 w-full" /></div>}
    </Sheet>
  );
}

interface SheetProps {
  /** Set where the sheet is about one automation from the start. */
  automation?: Of;
  /** The id of the schedule to change. */
  schedule?: string;
  onClose: () => void;
}

/** The automation with its questions, its handlers and the schedule to change. */
function useAbout(id: string, schedule?: string) {
  const [full, of, now] = useQueries({
    queries: [
      { ...fullQuery(id), enabled: id !== "" },
      { ...handlersQuery(id), enabled: id !== "" },
      { queryKey: ["automations", "schedule", schedule], queryFn: () => readHandler(schedule!), enabled: Boolean(schedule), staleTime: 0, gcTime: 0 },
    ],
  });
  const about: About | undefined = full.data && of.data && { full: full.data, of: of.data };
  return {
    about: schedule && !now.data ? undefined : about,
    now: now.data,
    failed: [full, of, now].some((q) => q.isError),
    again: () => [full, of, now].filter((q) => q.isError).forEach((q) => void q.refetch()),
  };
}

/** Adds a schedule, or changes one: when it runs, until when, and with which values (#3400, #3410). */
export function ScheduleSheet({ automation: given, schedule, onClose }: SheetProps) {
  const [picked, setPicked] = useState<PickItem | null>(null);
  const candidates = useCandidates();
  const id = given?.id ?? picked?.id ?? "";
  const { about, now, failed, again } = useAbout(id, schedule);
  const picker = given ? undefined : (
    <PickOneField label="Automation" required missing="Choose an automation." source={candidates} known={picked ? [picked] : []} value={picked?.id ?? null} onChange={(_, item) => setPicked(item)} />
  );
  if (!about) return <Waiting title={wordsOf(Boolean(schedule), false).title} onClose={onClose} picker={picker} failed={failed} onRetry={again} />;
  return <ScheduleForm key={id} about={about} now={now} picker={picker} onClose={onClose} />;
}
