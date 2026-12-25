import { useEffect, useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { readSection, saveSetting, sectionKey, useSettingSection, useTellOthers, type SectionSaved, type SectionView } from "@/api/admin/hooks/settingSections";
import { changedSince } from "@/api/changes";
import { useName } from "@/api/portal/hooks/names";
import type { SettingsSectionProps } from "@/components/ui/settings-section";
import { ChangedMeanwhile, sameValue } from "@/lib/detail";
import { changesOf, sayValue, type Change } from "@/lib/settings";
import { useAuthStore } from "@/stores/auth";
import { differs, goOn, meet, type SectionField, type SectionPlan } from "./meet";

const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);
const NO_CHANGES: Change[] = [];

/** Who saved something, for a sentence: "you", a name, or the address where there is none. */
export function useSaidName(email: string | undefined): string {
  const name = useName(email);
  const me = useAuthStore((s) => s.user?.email);
  if (!email) return "somebody else";
  return me?.toLowerCase() === email.toLowerCase() ? "you" : (name ?? email);
}

/** What the reader is changing, and the saved values they began from. */
interface Draft<S, T, F> {
  start: SectionView<S, F>;
  form: T;
}

/**
 * The section as the server has it. What was just saved is shown at once: the
 * query that everybody reads hands it on a moment later.
 */
function useView<S extends object, T, F>({ id, again }: SectionPlan<S, T, F>) {
  const query = useSettingSection<S, F>(id, again);
  const qc = useQueryClient();
  const [ahead, setAhead] = useState<{ over: SectionView<S, F> | undefined; view: SectionView<S, F> } | null>(null);
  const view = ahead && ahead.over === query.data ? ahead.view : query.data;
  const put = (next: SectionView<S, F>) => {
    setAhead({ over: query.data, view: next });
    qc.setQueryData(sectionKey(id), next);
  };
  return { query, view, put };
}

/**
 * The section after a save, read again: the server may tidy a value, and gives
 * the new version. The save has worked by then, so when this reading fails,
 * what was sent is shown.
 */
async function afterSave<S extends object, F>(start: SectionView<S, F>, sent: unknown): Promise<SectionView<S, F>> {
  try {
    return await readSection<S, F>(start.id);
  } catch {
    return { ...start, settings: { ...start.settings, ...(sent as object) }, version: "", changed_at: new Date().toISOString() };
  }
}

/** What is typed, over what is saved, and what happens when somebody else saves meanwhile. */
function useDraft<S extends object, T extends object, F>(plan: SectionPlan<S, T, F>, view: SectionView<S, F> | undefined) {
  const { fields, read } = plan;
  const [draft, setDraft] = useState<Draft<S, T, F> | null>(null);
  const typed = draft !== null && differs(fields, read(draft.start.settings), draft.form) ? draft : null;
  // With nothing typed that differs, the page follows what is saved.
  const start = typed ? typed.start : view;
  const was = useMemo(() => start && read(start.settings), [start, read]);
  const form = typed ? typed.form : was;
  const changes = useMemo(() => (typed ? changesOf(fields, read(typed.start.settings), typed.form) : NO_CHANGES), [typed, fields, read]);
  return { draft, setDraft, typed, start, was, form, changes };
}

type Drafting<S extends object, T extends object, F> = ReturnType<typeof useDraft<S, T, F>>;

/** What somebody else saved while the reader was typing. */
function useMeeting<S extends object, T extends object, F>({ fields, read }: SectionPlan<S, T, F>, view: SectionView<S, F> | undefined, { typed, setDraft }: Drafting<S, T, F>) {
  /** The version whose saver made the change the reader was making too. */
  const [same, setSame] = useState<string>();
  const met = useMemo(() => {
    if (!typed || !view || view.version === typed.start.version) return null;
    const was = read(typed.start.settings);
    return { ...meet(fields, was, typed.form, read(view.settings)), view, goOn: (keep?: (f: SectionField<T>) => boolean) => goOn(fields, was, typed.form, read(view.settings), keep) };
  }, [typed, view, fields, read]);
  useEffect(() => {
    if (!met?.agrees) return;
    const form = met.goOn();
    if (met.changed.length > 0 && !differs(fields, met.theirs, form)) setSame(met.view.version);
    setDraft({ start: met.view, form });
  }, [met, fields, setDraft]);
  const settle = (keep?: (f: SectionField<T>) => boolean) => met && setDraft({ start: met.view, form: met.goOn(keep) });
  return { met: met?.agrees ? null : met, settle, same: typed === null && same !== undefined && same === view?.version };
}

const loadOf = (failed: boolean, view: unknown): SettingsSectionProps["load"] => {
  if (view) return undefined;
  return failed ? "failed" : "loading";
};

/** Saving with the version it was read with, and going on when somebody else was first. */
function useSave<S extends object, T extends object, F>(plan: SectionPlan<S, T, F>, { setDraft, start, was, form }: Drafting<S, T, F>, put: (view: SectionView<S, F>) => void) {
  const { path, fields, read, write } = plan;
  const tellOthers = useTellOthers(plan.id);
  const send = async (from: SectionView<S, F>, mine: T, base: T, again: boolean): Promise<void> => {
    const sent = write(mine, base);
    try {
      await saveSetting(path, sent, from.version || undefined);
    } catch (err) {
      const since = changedSince(err);
      if (!since) throw err;
      const now = await readSection<S, F>(plan.id);
      const met = meet(fields, base, mine, read(now.settings));
      if (!met.agrees || !again) {
        put(now);
        throw new ChangedMeanwhile(null, since.by ?? "somebody else");
      }
      // What they changed is not what the reader is changing.
      return send(now, goOn(fields, base, mine, met.theirs), met.theirs, false);
    }
    const next = await afterSave<S, F>(from, sent);
    put(next);
    setDraft(null);
    tellOthers();
  };
  return async () => {
    if (start && form && was) await send(start, form, was, true);
  };
}

/** Empty, or off: nothing that somebody would want back. */
const isNothing = (v: unknown): boolean => v === null || v === "" || v === false || (typeof v === "object" && Object.values(v).every(isNothing));

/** What a setting shows beside its field: its name, its value in words, where that comes from, and the usual one. */
function useSetting<S extends object, T extends object, F>({ fields, read }: SectionPlan<S, T, F>, view: SectionView<S, F> | undefined, form: T | undefined, set: (part: Partial<T>) => void) {
  const usual = useMemo(() => {
    if (!view) return undefined;
    const values = Object.fromEntries(Object.entries(view.usual).map(([name, u]) => [name, u.value]));
    return read({ ...view.settings, ...values });
  }, [view, read]);
  const offered = (f: SectionField<T>, from: string) => {
    if (!view || !usual || !form || f.noUsual || f.secret) return undefined;
    const u = view.usual[from];
    if (!u || sameValue(usual[f.id], form[f.id]) || (u.source === "default" && isNothing(usual[f.id]))) return undefined;
    return { says: sayValue(f, usual), inFile: u.source === "config", onUse: () => set({ [f.id]: usual[f.id] } as Partial<T>) };
  };
  return (name: keyof T & string) => {
    const f = fields.find((x) => x.id === name)!;
    const from = f.from ?? name;
    const inFile = view?.sources[from] === "config";
    const usually = offered(f, from);
    return { id: name, label: f.label, says: form ? capital(sayValue(f, form)) : "", fromFile: inFile && !view?.can_save, inFile: inFile && view?.can_save && !usually, usual: usually };
  };
}

/** Who saved it last, or null where nobody has. */
function useSaved(view: SectionSaved | undefined): SettingsSectionProps["saved"] {
  const by = useSaidName(view?.changed_by);
  if (view && !view.changed_at) return null;
  return { at: view?.changed_at, by: view?.changed_by && by };
}

/** Their values, and which to keep. */
function clashOf<S extends object, T extends object, F>(them: string, { met, settle }: ReturnType<typeof useMeeting<S, T, F>>, typed: Draft<S, T, F> | null, was: T | undefined): SettingsSectionProps["clash"] {
  if (!met || !typed || !was) return undefined;
  const mine = (f: SectionField<T>) => (sameValue(was[f.id], typed.form[f.id]) ? undefined : capital(sayValue(f, typed.form)));
  return {
    by: them,
    at: met.view.changed_at,
    changes: met.changed.map((f) => ({ label: f.label, theirs: capital(sayValue(f, met.theirs)), mine: mine(f) })),
    onMine: () => settle(),
    onTheirs: () => settle((f) => !met.changed.includes(f)),
  };
}

const stillOf = (view: SectionSaved | undefined) => (view?.can_save === false ? (view.why_not ?? "This cannot be changed here.") : undefined);

/** Putting the saved values back. What it returns brings back what was typed. */
function discardOf<S extends object, T extends object, F>(fields: SectionField<T>[], { draft, setDraft }: Drafting<S, T, F>) {
  return () => {
    setDraft(null);
    // A password that was thrown away is typed again.
    const secrets = Object.fromEntries(fields.filter((f) => f.secret).map((f) => [f.id, null])) as Partial<T>;
    return () => draft && setDraft({ ...draft, form: { ...draft.form, ...secrets } });
  };
}

/**
 * One section of Settings: its values as they are saved, what was typed since,
 * and every way the two meet. What somebody else saves meanwhile is noticed
 * when the section is read again and when a save is refused, and is never
 * overwritten without a choice.
 */
export function useSection<S extends object, T extends object, F = object>(plan: SectionPlan<S, T, F>) {
  const { query, view, put } = useView(plan);
  const typing = useDraft(plan, view);
  const { setDraft, start, typed, was, form, changes } = typing;
  const meeting = useMeeting(plan, view, typing);
  const save = useSave(plan, typing, put);
  const saved = useSaved(start);
  const them = capital(useSaidName(view?.changed_by));
  const facts = view?.facts ?? undefined;
  const onAgain = () => void query.refetch();

  const set = (part: Partial<T>) => {
    if (start && form) setDraft({ start, form: { ...form, ...part } });
  };
  const setting = useSetting(plan, view, form, set);
  /** What the field of a setting needs. */
  const on = <K extends keyof T & string>(name: K) => ({
    label: plan.fields.find((f) => f.id === name)!.label,
    value: form![name],
    onChange: (value: T[K]) => set({ [name]: value } as unknown as Partial<T>),
  });
  const section: Omit<SettingsSectionProps, "title" | "children"> = {
    saved,
    changes,
    onSave: save,
    onDiscard: discardOf(plan.fields, typing),
    risks: typed && was ? plan.risks?.(was, typed.form, facts) : undefined,
    still: stillOf(view),
    note: meeting.same ? <><b>{them} made the same change.</b> There is nothing left to save.</> : undefined,
    clash: clashOf(them, meeting, typed, was),
    load: loadOf(query.isError, view),
    onAgain,
  };
  return { id: plan.id, form, was, dirty: changes.length > 0, view, facts, factsFailed: view?.facts_failed === true, onAgain, set, setting, on, section };
}

export type SectionOf<S extends object, T extends object, F = object> = ReturnType<typeof useSection<S, T, F>>;
