import { useEffect, useMemo, useRef, useState } from "react";
import { FolderKanban, Info, Plus, TriangleAlert } from "lucide-react";

import { useItemProjects, useItemsProjects, useProjects, type ProjectKind } from "@/api/portal/hooks/projects";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { ShareDialog } from "@/components/ShareDialog";
import { Button } from "@/components/ui/button";
import { ProgressBar } from "@/components/ui/job";
import { PickerTree } from "@/components/ui/picker-tree";
import { LoadingRows, NotLoaded, Note, Say } from "@/components/ui/say";
import { Sheet, type SheetQuestion } from "@/components/ui/sheet";
import { TreeSearch } from "@/components/ui/tree-move";
import { useEscapeFirst } from "@/lib/pickerEscape";
import type { TreeChoice } from "@/lib/pickerTree";
import { plural } from "@/lib/values";
import { NewProjectView, useNewProject } from "./NewProjectView";
import { changesOf, choicesOf, recentProjects, sayChanged, sayChanges, tooManyProjects, type Change } from "./projectChange";
import { useProjectSave, type Holds } from "./useProjectSave";

/** Something a project can link, as a menu names it. */
export interface Linkable {
  id: string;
  name: string;
}

interface Props {
  kind: ProjectKind;
  items: Linkable[];
  onClose: () => void;
  /** Goes to the project it was added to, from the message that says so. */
  onNavigate?: (path: string) => void;
}

const NOUNS: Partial<Record<ProjectKind, string>> = { asset: "asset", resource: "file", automation: "automation", prompt: "prompt", application: "application" };

/** Which of the items each project the reader is on has. */
function holdsOf(tags: Record<string, { id?: string }[]>): Holds {
  const holds = new Map<string, Set<string>>();
  for (const [item, refs] of Object.entries(tags)) {
    for (const { id } of refs) if (id) holds.set(id, (holds.get(id) ?? new Set()).add(item));
  }
  return holds;
}

/**
 * useHolds reads which projects have the items. One item is asked for on its
 * own: asked for among others, a secret also names projects that only use it.
 */
function useHolds(kind: ProjectKind, items: Linkable[]) {
  const one = items.length === 1 ? items[0]!.id : "";
  const single = useItemProjects(kind, one);
  const several = useItemsProjects(kind, one ? [] : items.map((i) => i.id));
  const [ofOne, ofSeveral] = [single.data, several.data];
  const holds = useMemo(() => holdsOf(ofOne ? { [one]: ofOne.projects } : (ofSeveral ?? {})), [one, ofOne, ofSeveral]);
  return { holds, asked: one ? single : several };
}

/** useAdding is the projects, which of them the items are in, and what was asked for. */
function useAdding({ kind, items, onClose, onNavigate }: Props) {
  const projects = useProjects("active");
  const { holds, asked: tags } = useHolds(kind, items);
  const save = useProjectSave(kind, items, holds);
  const [asked, setAsked] = useState<ReadonlyMap<string, boolean>>(new Map());

  const all = projects.data?.projects ?? [];
  const has = (id: string) => save.holds.get(id)?.size ?? 0;
  const now = new Set(all.filter((p) => has(p.id) >= items.length).map((p) => p.id));
  const part = new Set(all.filter((p) => has(p.id) > 0 && !now.has(p.id)).map((p) => p.id));
  // A project the reader only views is listed while an item is in it, and cannot be changed.
  const shown = all.filter((p) => p.role !== "viewer" || has(p.id) > 0);
  const viewed = new Set(shown.filter((p) => p.role === "viewer").map((p) => p.id));
  const chosen = new Set(shown.filter((p) => asked.get(p.id) ?? now.has(p.id)).map((p) => p.id));
  const choices: TreeChoice[] = choicesOf(shown).map((c) => ({
    ...c,
    reason: viewed.has(c.id) ? "Only the project’s team can take it out" : undefined,
    note: part.has(c.id) && !chosen.has(c.id) ? `${has(c.id)} of ${items.length} already in it` : now.has(c.id) && chosen.has(c.id) ? "Already in it" : undefined,
    error: save.errors[c.id],
  }));
  const changes = changesOf(asked, now);
  const nameOf = (id: string) => shown.find((p) => p.id === id)?.name ?? "the project";
  const goTo = (list: Change[]) => {
    const only = list.length === 1 && list[0]!.on ? list[0]!.id : "";
    return only && onNavigate ? () => onNavigate(`/projects/${encodeURIComponent(only)}`) : undefined;
  };
  const loading = projects.isLoading || tags.isLoading;
  const failed = projects.isError || tags.isError;
  return {
    choices, chosen, part, now, changes, save, nameOf,
    loading, failed,
    canChoose: !loading && !failed && choices.length > 0,
    retry: () => { void projects.refetch(); void tags.refetch(); },
    ask: (id: string, on: boolean) => {
      setAsked((was) => new Map(was).set(id, on));
      save.clear(id);
    },
    run: async () => {
      if (await save.save(changes, sayChanged(changes, nameOf), goTo(changes))) onClose();
    },
    /** Where a new project can stand: under one the reader works in. */
    parents: choicesOf(all.filter((p) => p.role !== "viewer")),
  };
}

type Adding = ReturnType<typeof useAdding>;

/** useViews is the list and the New project view, and what leaving either would lose. */
function useViews(adding: Adding) {
  const { changes, save, now } = adding;
  const [view, setView] = useState<"list" | "new">("list");
  const [text, setText] = useState("");
  const [asking, setAsking] = useState(false);
  const [made, setMade] = useState({ id: "", name: "" });
  const form = useNewProject(adding.parents, (id, name) => {
    adding.ask(id, true);
    setMade({ id, name });
    setView("list");
  });
  const isNew = view === "new";
  useEscapeFirst(!isNew && text !== "", () => setText(""));
  const empty = made.id && !now.has(made.id) ? made.name : "";
  return {
    isNew, form, text, setText, asking, setAsking, made: made.id,
    lost: isNew ? nameLost(form.typed) : changesLost(changes, save.ended.saved, empty),
    toNew: () => {
      form.start(text.trim());
      setText("");
      setView("new");
    },
    back: () => {
      if (form.typed) setAsking(true);
      else setView("list");
    },
    dropName: () => {
      form.start("");
      setAsking(false);
      setView("list");
    },
  };
}

/**
 * AddToProjectDialog says which projects an item, or several, are in (#2990,
 * #3296): a tick puts them in one, clearing it takes them out, and nothing
 * changes until the button is pressed. The items keep their own access.
 */
export function AddToProjectDialog(props: Props) {
  const { kind, items, onClose } = props;
  const adding = useAdding(props);
  const views = useViews(adding);
  const { isNew, form, lost } = views;
  const [sharing, setSharing] = useState(false);
  const several = items.length > 1;
  // Only an asset says whether the reader may share it.
  const onShare = kind === "asset" && !several ? () => setSharing(true) : undefined;
  const shared = { steps: { names: [], at: Number(isNew), onBack: views.back }, dirty: lost !== null, question: lost ?? undefined, onClose };
  return (
    <>
      {isNew
        ? <Sheet open {...shared} busy={form.busy} title="New project" onSubmit={() => void form.make()} footer={<NewButtons form={form} onCancel={views.back} />}><NewProjectView form={form} choices={adding.parents} /></Sheet>
        : <Sheet open {...shared} busy={adding.save.run !== null} title="Add to project" about={<span className="line-clamp-2 wrap-anywhere">{sayItems(kind, items)}</span>} footer={adding.canChoose && <ListButtons adding={adding} many={several} onNew={views.toNew} onClose={onClose} onShare={onShare} />}><List adding={adding} views={views} /></Sheet>}
      <ConfirmDialog
        open={views.asking}
        onOpenChange={views.setAsking}
        title="Leave without creating it?"
        description={`The name “${form.typed}” will be lost.`}
        confirmLabel="Leave"
        cancelLabel="Keep writing"
        onConfirm={views.dropName}
      />
      {sharing && <ShareDialog open onOpenChange={setSharing} target={{ type: "asset", id: items[0]!.id }} />}
    </>
  );
}

const sayItems = (kind: ProjectKind, items: Linkable[]) => (items.length === 1 ? items[0]!.name : plural(items.length, NOUNS[kind] ?? "item"));

const nameLost = (name: string): SheetQuestion | null =>
  name ? { title: "Leave without creating it?", text: `The name “${name}” will be lost.`, leave: "Leave", stay: "Keep writing" } : null;

function changesLost(changes: Change[], saved: number, made: string): SheetQuestion | null {
  if (changes.length === 0) return null;
  const kept = saved ? `${plural(saved, "change is", "changes are")} already saved. The others you ticked or cleared` : "The projects you ticked or cleared";
  return { title: "Leave without saving?", text: `${kept} will stay as they were.${made && ` The new project ${made} is kept, with nothing in it.`}`, leave: "Leave", stay: "Stay here" };
}

function List({ adding, views }: { adding: Adding; views: ReturnType<typeof useViews> }) {
  const { choices, chosen, part, now, save } = adding;
  const { text, setText, toNew } = views;
  if (adding.failed) return <NotLoaded what="Your projects" still="Nothing was changed." onRetry={adding.retry} />;
  if (adding.loading) return <div role="status" aria-label="Loading your projects"><LoadingRows /></div>;
  if (choices.length === 0) {
    return (
      <Say icon={FolderKanban} title="You are not in any project yet" actions={<Button type="button" onClick={toNew}><Plus aria-hidden />Create a project</Button>}>
        A project keeps everything about one piece of work together: files, pages, people and what is left to do.
      </Say>
    );
  }
  const first = [...new Set([...now, ...recentProjects()])];
  return (
    <Choosing made={views.made}>
      <div className="sticky -top-1 z-10 -my-1 bg-card py-1"><TreeSearch noun={{ one: "project", many: "projects" }} value={text} onChange={setText} /></div>
      <HowItWent save={save} />
      <PickerTree
        title="All projects"
        many
        items={choices}
        chosen={chosen}
        part={part}
        first={{ title: now.size ? "Already in, and used recently" : "Used recently", ids: first }}
        disabled={save.run !== null}
        onChange={adding.ask}
        text={text}
        whenNone={<><b className="wrap-anywhere">No project matches “{text.trim()}”.</b><Button type="button" variant="outline" wrap onClick={toNew}><Plus aria-hidden />Create “{text.trim().slice(0, 60)}”</Button></>}
      />
    </Choosing>
  );
}

/** The list starts with the cursor in its search box, or on the project that was just made. */
function Choosing({ made, children }: { made: string; children: React.ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  const start = useRef(made);
  useEffect(() => {
    const at = start.current ? `[data-choice="${CSS.escape(start.current)}"]` : "input[type=search]";
    // After the sheet has put the cursor on its title.
    const timer = setTimeout(() => box.current?.querySelector<HTMLElement>(at)?.focus());
    return () => clearTimeout(timer);
  }, []);
  return <div ref={box} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-4">{children}</div>;
}

const saved = (n: number) => (n ? `${plural(n, "change was", "changes were")} saved` : "");

function HowItWent({ save }: { save: Adding["save"] }) {
  const { run, errors, ended } = save;
  const bad = Object.keys(errors).length;
  if (run) {
    return (
      <div className="grid gap-1.5">
        <span role="status">Saving {run.at} of {run.total}</span>
        <ProgressBar share={((run.at - 1) / run.total) * 100} label="How far it is" />
      </div>
    );
  }
  return (
    <>
      {bad > 0 && <Note tone="error">{saved(ended.saved) && `${saved(ended.saved)}. `}{bad === 1 ? "One did not work. The reason is under its name." : `${bad} did not work. The reason is under each name.`}</Note>}
      {ended.stopped && <Note>Stopped. {saved(ended.saved) ? `${saved(ended.saved)} before that. ` : ""}The rest were not changed. Press the button below to go on.</Note>}
    </>
  );
}

function ListButtons({ adding, many, onNew, onClose, onShare }: { adding: Adding; many: boolean; onNew: () => void; onClose: () => void; onShare?: () => void }) {
  const { changes, save } = adding;
  const { run, ended, errors } = save;
  const over = tooManyProjects(changes);
  const again = changes.some((c) => errors[c.id]);
  const nothing = changes.length === 0;
  return (
    <div className="grid w-full min-w-0 gap-2.5">
      {over
        ? <p role="alert" className="flex items-start gap-2 text-xs text-destructive"><TriangleAlert aria-hidden className="mt-0.5 size-3.5 shrink-0" />{over}</p>
        : <Access many={many} onShare={onShare} />}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" variant="ghost" disabled={run !== null} onClick={onNew}><Plus aria-hidden />New project</Button>
        {run
          ? <Button type="button" variant="outline" className="ml-auto max-md:flex-1" busy={run.stopping && "Stopping…"} onClick={save.stop}>Stop</Button>
          : <Button type="button" variant="outline" className="ml-auto max-md:flex-1" onClick={onClose}>{nothing && ended.saved > 0 ? "Done" : "Cancel"}</Button>}
        <Button type="button" className="max-md:flex-1" busy={run !== null && "Saving…"} disabled={nothing || over !== ""} onClick={() => void adding.run()}>{again ? "Try again" : sayChanges(changes)}</Button>
      </div>
    </div>
  );
}

function Access({ many, onShare }: { many: boolean; onShare?: () => void }) {
  return (
    <p className="flex min-w-0 items-start gap-2 text-xs text-soft-foreground">
      <Info aria-hidden className="mt-0.5 size-3.5 shrink-0" />
      <span className="min-w-0">
        {many ? "They stay where they are. People in a project see one only if they can already open it." : "It stays where it is. People in a project see it only if they can already open it."}
        {onShare && <> <Button type="button" variant="link" className="h-auto min-w-11 px-0 text-xs max-md:min-h-11" onClick={onShare}>Share it</Button></>}
      </span>
    </p>
  );
}

function NewButtons({ form, onCancel }: { form: ReturnType<typeof useNewProject>; onCancel: () => void }) {
  return (
    <>
      <Button type="button" variant="outline" disabled={form.busy} onClick={onCancel}>Cancel</Button>
      <Button type="submit" busy={form.busy && "Creating…"} disabled={!form.ready}>Create and choose</Button>
    </>
  );
}
