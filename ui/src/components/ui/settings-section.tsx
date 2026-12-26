import * as React from "react";

import { ConfirmDialog } from "@/components/ConfirmDialog";
import { ChangedMeanwhile, saySaveFailed } from "@/lib/detail";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { useOwnHeading } from "@/lib/pageHeading";
import { sayNames, type Change, type Risk } from "@/lib/settings";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { sayDateAndHour } from "@/lib/values";
import { Button } from "./button";
import { Form } from "./form";
import { Loading, NotLoaded, Note } from "./say";
import { Skeleton } from "./skeleton";
import { When } from "./values";

/** What the list of sections needs to know of the one that is open. */
export interface SectionState {
  unsaved: boolean;
  /** Goes on to `name` when nothing would be lost, or when the person has said what to do with it. */
  ask: (name: string, go: () => void) => void;
}

export const SettingsContext = React.createContext<(state: SectionState | null) => void>(() => {});

/** What each setting needs to know of its section. */
export const SectionContext = React.createContext<{ still: boolean; changed: Set<string> }>({ still: false, changed: new Set() });

export interface SettingsSectionProps {
  title: string;
  /** What these settings are for, in a sentence. */
  about?: React.ReactNode;
  /** Who saved it last. Null when nobody has saved it yet. */
  saved?: { at?: string; by?: string } | null;
  /** When a change starts to work. */
  works?: string;
  /** What differs from the saved values: `changesOf`. */
  changes?: Change[];
  /**
   * Resolves once it is saved. An error says why it was not, and what was typed stays. `ChangedMeanwhile` when `clash` says it.
   * Left out for a list whose entries are saved one by one: there is no Save for the whole of it then.
   */
  onSave?: () => Promise<void>;
  /** Puts the saved values back. What it returns, if anything, undoes that. */
  onDiscard?: () => void | (() => void);
  /** What a save would do to many people. It is asked first, all of it at once. */
  risks?: Risk[];
  /** Why nothing can be changed, in sentences: this reader may only look, or there is nowhere to save it. */
  still?: string;
  /** Something here does not work now. */
  trouble?: React.ReactNode;
  /** Something to know before the settings, where nothing is wrong. */
  note?: React.ReactNode;
  /** Somebody else saved it meanwhile: their values, and which to keep. */
  clash?: { by: string; at?: string; changes: { label: string; theirs: string; mine?: string }[]; onMine: () => void; onTheirs: () => void };
  load?: "loading" | "failed";
  onAgain?: () => void;
  /** Shown inside another page, which has the main heading itself. */
  within?: boolean;
  /** Buttons beside the title: the page these settings are for. */
  actions?: React.ReactNode;
  /** Cards beside the settings, or below them where it is narrow. They are not part of what is saved. */
  side?: React.ReactNode;
  children: React.ReactNode;
}

type Asked = { kind: "risk"; then?: () => void } | { kind: "leave"; name: string; go: () => void } | { kind: "drop" } | null;

/** Runs once the question has closed and given the cursor back, so that a mistake can take it. */
function afterQuestion(run: () => void, tries = 60) {
  const open = document.querySelector("[data-slot=sheet-overlay]");
  if (open && tries > 0) requestAnimationFrame(() => afterQuestion(run, tries - 1));
  else setTimeout(run);
}

const NONE: Change[] = [];

/** Saving, and every way out while something is not saved. */
function useSaving({ title, changes = NONE, onSave, onDiscard, risks = [] }: SettingsSectionProps, form: React.RefObject<HTMLDivElement | null>) {
  const [saving, setSaving] = React.useState(false);
  const [failed, setFailed] = React.useState("");
  const [saved, setSaved] = React.useState("");
  const [asked, setAsked] = React.useState<Asked>(null);
  // Where to go once it is saved.
  const next = React.useRef<(() => void) | undefined>(undefined);
  const dirty = changes.length > 0;
  const release = useUnsavedChangesGuard(dirty);
  const bar = () => form.current?.querySelector<HTMLElement>("[data-save]");

  const write = async (then?: () => void) => {
    const names = sayNames(changes.map((c) => c.label));
    setSaving(true);
    setFailed("");
    try {
      await onSave?.();
      setSaved(names);
      const go = then ?? next.current;
      if (go) {
        release();
        go();
        toast({ text: `${title} saved` });
      }
    } catch (err) {
      if (!(err instanceof ChangedMeanwhile)) setFailed(saySaveFailed(err));
      bar()?.focus();
    } finally {
      next.current = undefined;
      setSaving(false);
    }
  };
  const save = (then?: () => void) => {
    if (saving || !dirty) return;
    if (risks.length) setAsked({ kind: "risk", then });
    else void write(then);
  };
  const discard = () => {
    const undo = onDiscard?.();
    setFailed("");
    return undo;
  };
  const ask = (name: string, go: () => void) => {
    if (saving) {
      next.current = go;
      toast({ text: `Saving. ${name} opens next.` });
    } else if (dirty) setAsked({ kind: "leave", name, go });
    else go();
  };
  return { saving, failed: dirty ? failed : "", saved, asked, setAsked, dirty, release, write, save, discard, ask };
}

type Saving = ReturnType<typeof useSaving>;

/**
 * One section of settings, saved as a whole by one button that is always in
 * view, with what changed beside it. A change that affects many people is
 * asked about first, and nothing typed is lost without a question.
 */
export function SettingsSection(props: SettingsSectionProps) {
  if (!props.load) return <Loaded {...props} />;
  return (
    <div data-slot="settings-section" className="grid grid-cols-[minmax(0,1fr)] gap-4">
      <Top {...props} />
      {props.load === "failed" ? <NotLoaded what="These settings" still="No settings were changed." onRetry={props.onAgain} /> : <Loading label={`Loading ${props.title}`}><Waiting /></Loading>}
    </div>
  );
}

/** The shape of a form: a card with fields under their names. */
const Waiting = () => (
  <div className="grid gap-5 rounded-lg border bg-card p-3 md:p-4">
    {["w-28", "w-20", "w-36", "w-24"].map((w) => <div key={w} className="grid gap-2"><Skeleton className={cn("h-3", w)} /><div className="h-8 max-w-120 rounded-md border" /></div>)}
  </div>
);

function Loaded(props: SettingsSectionProps) {
  const { changes = NONE, clash, still, side, children } = props;
  const form = React.useId();
  const box = React.useRef<HTMLDivElement>(null);
  const saving = useSaving(props, box);
  const tell = React.useContext(SettingsContext);
  const { ask, dirty } = saving;
  const latest = React.useRef(ask);
  React.useEffect(() => { latest.current = ask; });
  React.useEffect(() => {
    tell({ unsaved: dirty, ask: (name, go) => latest.current(name, go) });
    return () => tell(null);
  }, [tell, dirty]);
  const state = React.useMemo(() => ({ still: Boolean(still), changed: new Set(changes.map((c) => c.id)) }), [still, changes]);
  const send = () => (document.getElementById(form) as HTMLFormElement | null)?.requestSubmit();
  // Sent by the form itself, so that a mistake stops it and is shown.
  const then = React.useRef<(() => void) | undefined>(undefined);
  const saveAndGo = (go: () => void) => {
    saving.setAsked(null);
    afterQuestion(() => {
      then.current = go;
      send();
      then.current = undefined;
    });
  };
  const keys = (e: React.KeyboardEvent) => {
    // What is typed in a dialog over the page is not part of the page.
    if (e.key !== "s" || !(e.ctrlKey || e.metaKey) || still || !e.currentTarget.contains(e.target as Node)) return;
    e.preventDefault();
    send();
  };
  return (
    <SectionContext.Provider value={state}>
      <div ref={box} data-slot="settings-section" data-ready className="@container grid grid-cols-[minmax(0,1fr)] gap-4" onKeyDown={keys}>
        <Top {...props} />
        <Notes {...props} />
        {clash && <Clash {...clash} onDone={() => box.current?.querySelector<HTMLElement>("[data-save]")?.focus()} />}
        <div className={cn("grid grid-cols-[minmax(0,1fr)] items-start gap-3.5", side && "@4xl:grid-cols-[minmax(0,1fr)_minmax(17.5rem,22.5rem)]")}>
          <Main form={props.onSave && form} onSubmit={() => saving.save(then.current)}>{children}</Main>
          {side && <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">{side}</div>}
        </div>
        {props.onSave && !still && <SaveBar saving={saving} changes={changes} clash={Boolean(clash)} form={form} />}
        <Questions title={props.title} changes={changes} risks={props.risks ?? []} saving={saving} onSaveAndGo={saveAndGo} />
      </div>
    </SectionContext.Provider>
  );
}

/** The settings. They are one form where they are saved as a whole. */
function Main({ form, onSubmit, children }: { form?: string; onSubmit: () => void; children: React.ReactNode }) {
  if (!form) return <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">{children}</div>;
  return <Form id={form} className="gap-3.5" onSubmit={onSubmit}>{children}</Form>;
}

function PageTitle({ children }: { children: string }) {
  useOwnHeading();
  return <h1 data-settings-title tabIndex={-1} className="text-lg font-semibold outline-none">{children}</h1>;
}

function Notes({ still, note, trouble }: SettingsSectionProps) {
  return (
    <>
      {still && <Note><Still why={still} /></Note>}
      {note && <Note>{note}</Note>}
      {trouble && <Note tone="warn">{trouble}</Note>}
    </>
  );
}

/** The answer in bold, and what can be done about it. */
function Still({ why }: { why: string }) {
  const end = why.indexOf(". ") + 1;
  return end ? <><b>{why.slice(0, end)}</b>{why.slice(end)}</> : <>{why}</>;
}

function LastSaved({ saved }: { saved: SettingsSectionProps["saved"] }) {
  if (saved === null) return <>Default settings. </>;
  const { at, by } = saved ?? {};
  if (!at && !by) return null;
  return <>Last saved{at && ` ${sayDateAndHour(new Date(at))}`}{by && ` by ${by}`}. </>;
}

function Top({ title, about, saved, works, onSave, still, load, within, actions }: SettingsSectionProps) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-x-3 gap-y-2">
      <div className="min-w-0 max-w-225 flex-[1_1_18rem] wrap-anywhere">
        {within ? <h2 data-settings-title tabIndex={-1} className="text-lg font-semibold outline-none">{title}</h2> : <PageTitle>{title}</PageTitle>}
        {about && <p className="text-muted-foreground">{about}</p>}
        {/* Its line is kept while it loads, so that the settings do not move. */}
        {!still && onSave && <p className="min-h-[1.45em] text-muted-foreground">{!load && <><LastSaved saved={saved} />{works}</>}</p>}
      </div>
      {actions && !load && <div className="flex flex-wrap gap-2">{actions}</div>}
    </div>
  );
}

function whyNot(saving: Saving, clash: boolean) {
  if (saving.saving) return undefined;
  if (clash) return "Select which values to keep first.";
  return saving.dirty ? undefined : "There are no changes to save.";
}

function SaveBar({ saving, changes, clash, form }: { saving: Saving; changes: Change[]; clash: boolean; form: string }) {
  const { dirty, saved, failed } = saving;
  const rest = saved ? `Saved: ${saved}` : "All changes saved";
  return (
    <div data-slot="save-bar" className="sticky -bottom-3 z-10 -mx-3 sm:-bottom-6 flex flex-wrap items-center gap-2 border-t bg-background px-3 py-2.5">
      {failed && <Note tone="error" className="w-full">{failed}</Note>}
      <Button type="submit" form={form} data-save busy={saving.saving && "Saving…"} reason={whyNot(saving, clash)}>{failed ? "Try again" : "Save"}</Button>
      <Button type="button" variant="outline" disabled={saving.saving || !dirty} onClick={() => saving.setAsked({ kind: "drop" })}>Discard changes</Button>
      <span role="status" className="min-w-0 text-xs text-muted-foreground wrap-anywhere max-md:w-full">{dirty ? `Changed: ${sayNames(changes.map((c) => c.label))}` : rest}</span>
    </div>
  );
}

function Clash({ by, at, changes, onMine, onTheirs, onDone }: NonNullable<SettingsSectionProps["clash"]> & { onDone: () => void }) {
  const choose = (run: () => void) => () => {
    run();
    onDone();
  };
  const values = changes.length > 1 ? "values" : "value";
  return (
    <div role="alert">
      <Note tone="warn" title={<>{by} saved this section {at ? <When at={at} /> : "while you were changing it"}</>}>
        <dl className="my-1.5 grid gap-1.5">
          {changes.map((c) => <div key={c.label}><dt className="font-semibold">{c.label}</dt><dd>{c.theirs}{c.mine !== undefined && `. Your value: ${c.mine}`}</dd></div>)}
        </dl>
        <div className="flex flex-wrap gap-2">
          <Button type="button" variant="outline" onClick={choose(onMine)}>Keep my {values}</Button>
          <Button type="button" variant="outline" onClick={choose(onTheirs)}>Use {by.split(" ")[0]}’s {values}</Button>
        </div>
      </Note>
    </div>
  );
}

/** What changed, the old value and the new one. */
function Changes({ changes }: { changes: Change[] }) {
  return (
    <dl tabIndex={0} aria-label="What changed" className="grid max-h-55 gap-1.5 overflow-y-auto">
      {changes.map((c) => (
        <div key={c.id} className="wrap-anywhere">
          <dt className="font-semibold text-foreground">{c.label}</dt>
          <dd>{c.was !== undefined && <>{c.was} <span role="img" aria-label="changes to">→</span> </>}{c.now}</dd>
        </div>
      ))}
    </dl>
  );
}

interface QuestionProps {
  title: string;
  changes: Change[];
  risks: Risk[];
  saving: Saving;
  onSaveAndGo: (go: () => void) => void;
}

/** The one question that is open. What was asked is still read while it closes. */
function Questions(props: QuestionProps) {
  const { asked } = props.saving;
  const last = React.useRef(asked);
  if (asked) last.current = asked;
  const shown = asked ?? last.current;
  if (!shown) return null;
  if (shown.kind === "risk") return <RiskQuestion {...props} then={shown.then} />;
  if (shown.kind === "leave") return <LeaveSection {...props} go={shown.go} />;
  return <DropQuestion {...props} />;
}

const asking = ({ asked, setAsked }: Saving) => ({
  open: asked !== null,
  onOpenChange: (open: boolean) => { if (!open) setAsked(null); },
  cancelLabel: "Keep editing",
});

function RiskQuestion({ risks, saving, then }: QuestionProps & { then?: () => void }) {
  const go = () => {
    saving.setAsked(null);
    void saving.write(then);
  };
  const one = risks[0];
  if (risks.length === 1 && one) return <ConfirmDialog {...asking(saving)} title={one.title} description={one.text} confirmLabel={one.act} onConfirm={go} />;
  return (
    <ConfirmDialog
      {...asking(saving)}
      title="Save all of these changes?"
      description={risks.map((r) => <p key={r.title} className="mb-2 last:mb-0"><b className="block text-foreground">{r.title.replace(/\?$/, "")}</b>{r.text}</p>)}
      confirmLabel="Save all"
      onConfirm={go}
    />
  );
}

function LeaveSection({ title, changes, saving, onSaveAndGo, go }: QuestionProps & { go: () => void }) {
  const leave = () => {
    saving.setAsked(null);
    saving.discard();
    saving.release();
    go();
  };
  return (
    <ConfirmDialog
      {...asking(saving)}
      title={`Save your changes to ${title}?`}
      description={<Changes changes={changes} />}
      confirmLabel="Save and continue"
      other={{ label: "Leave without saving", onPress: leave }}
      onConfirm={() => onSaveAndGo(go)}
    />
  );
}

function DropQuestion({ changes, saving }: QuestionProps) {
  const drop = () => {
    saving.setAsked(null);
    const undo = saving.discard();
    toast({ text: "Changes discarded", undo: undo || undefined });
  };
  return <ConfirmDialog {...asking(saving)} title="Discard your changes?" description={<Changes changes={changes} />} confirmLabel="Discard changes" onConfirm={drop} />;
}
