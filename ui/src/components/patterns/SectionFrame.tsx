import { createContext, useContext, useLayoutEffect, useMemo, useState, type ReactNode } from "react";

import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { PageHeader } from "./PageHeader";

export interface SectionPart {
  id: string;
  label: string;
  path: string;
  /** What the tab is for. */
  about: string;
  /** After its label: how many wait there. */
  badge?: ReactNode;
}

export interface SectionFrameProps {
  title: string;
  parts: SectionPart[];
  /** The part that is open. */
  open: string;
  /** What the open part is for, where that depends on what it shows. */
  about?: string;
  /** Between the tabs and the description: which list of the part is shown. */
  bar?: ReactNode;
  onNavigate: (path: string) => void;
  children: ReactNode;
}

/** The frame a page stands in already, and the way to change its description. */
const Around = createContext<{ title: string; say: (about: string | undefined) => void } | null>(null);

/**
 * The title and the one row of tabs of a section, over the list that is open.
 *
 * The routes draw it around the pages of a section, so it stays when another
 * tab is opened and only what is under the tabs changes. A page draws it too,
 * for where it is shown by itself. Inside the routes' frame that second one
 * adds nothing but its description.
 */
export function SectionFrame(props: SectionFrameProps) {
  const around = useContext(Around);
  return around?.title === props.title ? <Inside about={props.about} say={around.say}>{props.children}</Inside> : <Frame {...props} />;
}

function Inside({ about, say, children }: { about?: string; say: (about: string | undefined) => void; children: ReactNode }) {
  useLayoutEffect(() => {
    say(about);
    return () => say(undefined);
  }, [about, say]);
  return children;
}

function Frame({ title, parts, open, about, bar, onNavigate, children }: SectionFrameProps) {
  const [said, setSaid] = useState<string>();
  const around = useMemo(() => ({ title, say: setSaid }), [title]);
  const text = said ?? about ?? parts.find((p) => p.id === open)?.about;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-4">
      <PageHeader title={title} />
      <Tabs value={open} onValueChange={(id) => onNavigate(parts.find((p) => p.id === id)!.path)}>
        <TabsList aria-label={`Parts of ${title}`}>{parts.map((p) => <TabsTrigger key={p.id} value={p.id}>{p.label}{p.badge}</TabsTrigger>)}</TabsList>
      </Tabs>
      {bar}
      {text && <p className="max-w-[78ch] text-muted-foreground">{text}</p>}
      <Around.Provider value={around}>{children}</Around.Provider>
    </div>
  );
}
