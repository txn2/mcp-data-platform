import { useRef, type ReactNode } from "react";
import { PanelRight } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useElementWidth } from "@/hooks/useElementWidth";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { HeadLabel, ReadingHead, type ReadingHeadProps } from "./ReadingHead";

export interface ReadingTab {
  id: string;
  label: string;
  count?: number;
  content: ReactNode;
}

interface Props extends Omit<ReadingHeadProps, "actions"> {
  /** What the thing is called on its tab: "Asset". */
  word: string;
  actions: ReactNode;
  /** The last of the actions: the menu. */
  menu: ReactNode;
  /** What to know before reading it. */
  notes?: ReactNode;
  /** The thing itself. It fills the window. */
  children: ReactNode;
  tabs: ReadingTab[];
  /** The part that is open beside it, or "". */
  tab: string;
  onTab: (tab: string) => void;
}

/** From this width what is known of it stands beside it. */
const BESIDE = 860;
const ITSELF = "itself";

const Toggle = ({ open, onOpen }: { open: boolean; onOpen: (open: boolean) => void }) => (
  <Button type="button" variant="outline" aria-expanded={open} onClick={() => onOpen(!open)}>
    <PanelRight aria-hidden /><HeadLabel>{open ? "Hide details" : "Details"}</HeadLabel>
  </Button>
);

/** Beside its parts the thing is always there, so it is no tab: `word` names it then. It is kept while another tab is read. */
function Itself({ word, hidden, children }: { word: string | false; hidden: boolean; children: ReactNode }) {
  return (
    <TabsContent
      value={ITSELF}
      forceMount
      tabIndex={-1}
      {...(word && { role: "group", "aria-labelledby": undefined, "aria-label": word })}
      className={cn("flex min-w-0 flex-col max-md:h-[72dvh] max-md:min-h-95 md:min-h-0 md:flex-1", hidden && "hidden")}
    >
      {children}
    </TabsContent>
  );
}

function PartsList({ word, tabs }: { word: string; tabs: Omit<ReadingTab, "content">[] }) {
  return (
    <TabsList look="choice" aria-label={`Sections of this ${word.toLowerCase()}`}>
      {tabs.map(({ id, label, count }) => <TabsTrigger key={id} value={id}>{label}{Boolean(count) && <span className="font-normal text-muted-foreground">{sayCount(count!)}</span>}</TabsTrigger>)}
    </TabsList>
  );
}

/** The part that is open. Beside the thing it scrolls by itself, below the list of the parts. */
function OpenPart({ part, list }: { part: ReadingTab; list: ReactNode }) {
  return (
    <div className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-3", list && "min-h-0 overflow-y-auto")}>
      {list && <div className="min-h-9">{list}</div>}
      <TabsContent value={part.id} className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">{part.content}</TabsContent>
    </div>
  );
}

/**
 * One thing to read: it takes the whole window, and what is known of it opens
 * beside it. Where there is no room beside, it is the first of the tabs.
 */
export function ReadingPage({ word, actions, menu, notes, children, tabs, tab, onTab, ...head }: Props) {
  const box = useRef<HTMLDivElement>(null);
  const beside = useElementWidth(box, 1100) >= BESIDE;
  const open = tabs.find((t) => t.id === tab);
  const toggle = beside && <Toggle open={Boolean(open)} onOpen={(on) => onTab(on ? tabs[0]!.id : "")} />;
  const list = beside
    ? { above: null, aside: <PartsList word={word} tabs={tabs} /> }
    : { above: <PartsList word={word} tabs={[{ id: ITSELF, label: word }, ...tabs]} />, aside: null };
  return (
    <div ref={box} data-slot="reading-page" className="flex flex-col gap-3 md:h-full md:min-h-120">
      <ReadingHead {...head} actions={<>{actions}{toggle}{menu}</>} />
      {notes}
      <Tabs value={open?.id ?? ITSELF} onValueChange={(t) => onTab(t === ITSELF ? "" : t)} className={cn("min-w-0 flex-1 gap-3 md:min-h-0", beside && open && "md:grid md:grid-cols-[minmax(0,1fr)_25rem]")}>
        {list.above}
        <Itself word={beside && word} hidden={Boolean(list.above && open)}>{children}</Itself>
        {open && <OpenPart part={open} list={list.aside} />}
      </Tabs>
    </div>
  );
}
