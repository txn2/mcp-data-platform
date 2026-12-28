import { useCallback, useEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { House, LayoutGrid, Pencil, Plus, RotateCcw, Undo2 } from "lucide-react";

import { useProjects } from "@/api/portal/hooks/projects";
import { PageTitle } from "@/components/patterns/PageTitle";
import { Button } from "@/components/ui/button";
import { Say } from "@/components/ui/say";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { toast } from "@/lib/toast";
import { AddWidget } from "./layout/AddWidget";
import { added, allowed, settingsOf, specOf, type Item } from "./layout/arrangement";
import { heightKept } from "./layout/heights";
import { HomeGrid } from "./layout/HomeGrid";
import { columnAtEnd } from "./layout/place";
import { useHome, type Home } from "./layout/useHome";
import type { Held } from "./layout/WidgetFrame";
import type { Go } from "./widgets/contract";

/** Whether a widget is on Home now: one that is hidden while empty is not, nor while nobody knows yet whether it is empty. */
function inSight(item: Item, held: Held, editing: boolean): boolean {
  if (editing || settingsOf(item).hide !== true) return true;
  return held === undefined ? (heightKept(item.id) ?? 0) > 0 : held !== 0;
}

/** Sorts the widgets a person has into those in sight and those that are empty and hidden. */
function useSight(home: Home) {
  const portal = usePortalAccess();
  const [held, setHeld] = useState<Record<string, Held>>({});
  const onHeld = useCallback((id: string, now: Held) => setHeld((all) => (all[id] === now && id in all ? all : { ...all, [id]: now })), []);
  const mine = home.items.filter((it) => allowed(it.kind, portal));
  const sight = mine.filter((it) => inSight(it, held[it.id], home.editing));
  return { onHeld, sight, away: mine.filter((it) => !sight.includes(it)), nothing: mine.length > 0 && mine.every((it) => held[it.id] === 0) };
}

/** What just happened, for a person who does not see it. */
function useSaid() {
  const [text, setText] = useState("");
  // Emptied first, so that the same words are read again.
  const say = useCallback((next: string) => {
    setText("");
    setTimeout(() => setText(next), 30);
  }, []);
  return { say, live: <div role="status" className="sr-only">{text}</div> };
}

/** The first page of the portal: widgets that each person arranges (#3650). */
export function HomePage({ onNavigate }: { onNavigate: Go }) {
  const home = useHome();
  return home.ready ? <Arranged home={home} onNavigate={onNavigate} /> : <Title />;
}

/** The window of all widgets, and what a widget that is added does to the page. */
function useAdding(home: Home, sight: Item[], page: RefObject<HTMLDivElement | null>) {
  const [adding, setAdding] = useState(false);
  const [fresh, setFresh] = useState("");
  const add = (kind: string) => {
    const { name, width } = specOf(kind)!;
    const next = added(home.items, kind, columnAtEnd(sight, width, page.current?.clientWidth ?? 0, (id) => (heightKept(id) ?? 200) + 60));
    home.change(next);
    setFresh(next[next.length - 1]!.id);
    toast({ text: `${name} is added at the end of Home.` });
  };
  const shut = () => {
    setAdding(false);
    if (fresh) setTimeout(() => page.current?.querySelector("[data-fresh]")?.scrollIntoView({ block: "center" }));
  };
  return { adding: adding && home.editing, setAdding, fresh, setFresh, add, shut };
}

function Arranged({ home, onNavigate }: { home: Home; onNavigate: Go }) {
  const { external } = usePortalAccess();
  const { onHeld, sight, away, nothing } = useSight(home);
  const { say, live } = useSaid();
  const page = useRef<HTMLDivElement>(null);
  const { adding, setAdding, fresh, setFresh, add, shut } = useAdding(home, sight, page);
  const projects = useProjects("any", !external);
  useUnsavedChangesGuard(home.dirty);
  const edit = (withAdd = false) => {
    setFresh("");
    home.begin();
    setAdding(withAdd);
    say("Editing Home");
  };
  // On the first day, with nothing anywhere and nothing arranged.
  const firstDay = nothing && !home.own && !home.editing;
  return (
    <div ref={page} className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <Top home={home} onAdd={() => setAdding(true)} onEdit={() => edit()} />
      {live}
      {sight.length === 0 && <Bare home={home} guest={external} firstDay={firstDay} hidden={away.length > 0} nothing={nothing} onAdd={() => (home.editing ? setAdding(true) : edit(true))} onNavigate={onNavigate} />}
      {firstDay && sight.length > 0 && <Welcome guest={external} onNavigate={onNavigate} />}
      <div className={firstDay ? "hidden" : undefined}>
        <HomeGrid home={home} sight={sight} away={away} fresh={fresh} projects={projects.data?.projects} onHeld={onHeld} onNavigate={onNavigate} say={say} />
      </div>
      {adding && <AddWidget items={home.items} onAdd={add} onClose={shut} onNavigate={onNavigate} />}
    </div>
  );
}

const Title = ({ children }: { children?: ReactNode }) => (
  <div className="flex min-h-8 items-center justify-between gap-3">
    <PageTitle tabIndex={-1} className="text-lg outline-none">Home</PageTitle>
    {children}
  </div>
);

function Top({ home, onAdd, onEdit }: { home: Home; onAdd: () => void; onEdit: () => void }) {
  if (home.editing) return <EditBar home={home} onAdd={onAdd} />;
  if (!home.unread) return <Title><Button type="button" variant="outline" data-home-edit onClick={onEdit}><Pencil aria-hidden />Edit</Button></Title>;
  return (
    <>
      <Title />
      <Say error small icon={LayoutGrid} title="Your arrangement of Home could not be loaded" actions={<Button type="button" variant="outline" onClick={home.retry}>Try again</Button>}>This is the default Home.</Say>
    </>
  );
}

/** A Home on which no widget is in sight, and why. While the hidden ones still load it says nothing. */
function Bare({ home, guest, firstDay, hidden, nothing, onAdd, onNavigate }: { home: Home; guest: boolean; firstDay: boolean; hidden: boolean; nothing: boolean; onAdd: () => void; onNavigate: Go }) {
  if (firstDay) return <Welcome guest={guest} onNavigate={onNavigate} />;
  if (!hidden) return <NoWidgets isDefault={home.isDefault} onAdd={onAdd} onReset={() => home.change(home.defaults, "Home is at its default.")} />;
  if (!nothing) return null;
  return <div className="rounded-lg border bg-card px-5"><Say icon={LayoutGrid} title="Nothing to show now">The widgets on your Home are hidden while they are empty. Select Edit to see them.</Say></div>;
}

/** What can be done while Home is edited. It stays in sight while the page scrolls. */
function EditBar({ home, onAdd }: { home: Home; onAdd: () => void }) {
  const reset = () => {
    home.change(home.defaults);
    toast({ text: "This is the default. Select Done to keep it." });
  };
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    heading.current?.focus({ preventScroll: true });
    // Whichever way editing ends, the cursor is on Edit again.
    return () => void setTimeout(() => document.querySelector<HTMLElement>("[data-home-edit]")?.focus({ preventScroll: true }));
  }, []);
  return (
    <div className="sticky -top-3 z-30 border-b bg-background py-2.5 md:-top-6">
      <div className="flex flex-wrap items-center gap-2">
        <PageTitle ref={heading} tabIndex={-1} className="mr-1 text-lg outline-none max-md:basis-full">Edit Home</PageTitle>
        <span className="min-w-0 flex-[1_1_12.5rem] text-muted-foreground max-md:hidden">Drag a widget to move it. Drag its right edge to change its width.</span>
        <Button type="button" variant="outline" className="max-md:flex-auto" onClick={onAdd}><Plus aria-hidden />Add widget</Button>
        <Button type="button" variant="outline" className="max-md:flex-auto" reason={home.isDefault ? "Home is at its default" : undefined} onClick={reset}><RotateCcw aria-hidden />Reset to default</Button>
        <Button type="button" variant="outline" className="max-md:flex-auto" disabled={!home.canUndo} onClick={home.undo}><Undo2 aria-hidden />Undo</Button>
        <Button type="button" variant="outline" className="max-md:flex-auto md:ml-3" onClick={home.cancel}>Cancel</Button>
        <Button type="button" className="max-md:flex-auto" busy={home.saving && "Saving"} onClick={() => void home.done()}>Done</Button>
      </div>
      {home.failure && <p role="alert" className="pt-2 text-destructive">{home.failure} Your changes are still here.</p>}
    </div>
  );
}

function NoWidgets({ isDefault, onAdd, onReset }: { isDefault: boolean; onAdd: () => void; onReset: () => void }) {
  return (
    <div className="rounded-lg border bg-card px-5">
      <Say
        icon={LayoutGrid}
        title="Your Home has no widgets"
        actions={
          <>
            <Button type="button" onClick={onAdd}><Plus aria-hidden />Add widget</Button>
            {!isDefault && <Button type="button" variant="outline" onClick={onReset}><RotateCcw aria-hidden />Reset to default</Button>}
          </>
        }
      >
        Add the ones you need, or go back to the default.
      </Say>
    </div>
  );
}

function Welcome({ guest, onNavigate }: { guest: boolean; onNavigate: Go }) {
  if (guest) return <div className="rounded-lg border bg-card px-5"><Say icon={House} title="Nothing has been shared with you">Items other people share with you appear here.</Say></div>;
  return (
    <div className="rounded-lg border bg-card px-5">
      <Say
        icon={House}
        title="Welcome"
        actions={
          <>
            <Button type="button" onClick={() => onNavigate("/assets")}>Go to Assets</Button>
            <Button type="button" variant="outline" onClick={() => onNavigate("/projects")}>Go to Projects</Button>
          </>
        }
      >
        Requests that need your answer, recently opened items and your projects appear here.
      </Say>
    </div>
  );
}
