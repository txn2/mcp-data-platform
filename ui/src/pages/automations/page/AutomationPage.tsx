import { useState, type ReactNode } from "react";
import { SearchX } from "lucide-react";

import { useAutomationsChanged } from "@/api/automations/list";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useIsMobile } from "@/hooks/useIsMobile";
import { goBack, usePlaceName } from "@/lib/goBack";
import { WriteAbout } from "../about/WriteAbout";
import { useParams } from "../parts/useParams";
import { toAutomation, type Base } from "../routes";
import { titleOf, type Navigate } from "../words";
import { Head } from "./Head";
import { Notices } from "./Notices";
import { OverPage } from "./OverPage";
import { PartOf } from "./PartOf";
import { partOf, tabOf, tabsOf, type Tab } from "./tabs";
import { sayStillOff, useSwitch } from "./TurnOff";
import { useOne, type One, type Over } from "./useOne";

interface Props {
  id: string;
  /** The part in the address: "runs", "versions". */
  part?: string;
  /** The run in the address, on its own page. */
  run?: string;
  base: Base;
  currentPath: string;
  onNavigate: Navigate;
}

/** The page has one title in every state, and the way back to the list. */
function Bare({ base, onNavigate, children }: Pick<Props, "base" | "onNavigate"> & { children: ReactNode }) {
  return (
    <div className="grid gap-3">
      <PageHeader backLabel="Automations" onBack={() => goBack(onNavigate, base)} title="Automation" />
      {children}
    </div>
  );
}

function PartTabs({ tabs, at, onTab }: { tabs: { id: Tab; label: string }[]; at: Tab; onTab: (tab: Tab) => void }) {
  const phone = useIsMobile();
  const go = (id: string) => onTab(id as Tab);
  if (phone) {
    return (
      <Select value={at} onValueChange={go}>
        <SelectTrigger aria-label="Part of this automation" className="w-full"><SelectValue /></SelectTrigger>
        <SelectContent>{tabs.map((t) => <SelectItem key={t.id} value={t.id}>{t.label}</SelectItem>)}</SelectContent>
      </Select>
    );
  }
  return (
    <Tabs value={at} onValueChange={go} activationMode="manual">
      <TabsList aria-label="Parts of this automation">{tabs.map((t) => <TabsTrigger key={t.id} value={t.id}>{t.label}</TabsTrigger>)}</TabsList>
    </Tabs>
  );
}

/** One automation: whether it works, what it is, and its parts (#3405). */
export function AutomationPage(props: Props) {
  const { id, base, currentPath, onNavigate } = props;
  const [over, setOver] = useState<Over>(null);
  const { row, full, admin, writer, nameOf, missing, failed, again } = useOne(id);
  usePlaceName(row && titleOf(row));
  if (missing) {
    return (
      <Bare {...props}>
        <Say icon={SearchX} title="Automation not found" actions={<Button type="button" onClick={() => onNavigate(base)}>Go to Automations</Button>}>
          It was deleted, or you do not have access to it. If you got a link, ask the person who sent it.
        </Say>
      </Bare>
    );
  }
  if (!row || !full) return <Bare {...props}>{failed ? <NotLoaded what="The automation" still="Its schedule and its runs are not affected." onRetry={again} /> : <Loading label="Loading the automation" />}</Bare>;
  const one: One = {
    id, row, full, admin, base, currentPath, nameOf,
    can: row.can_change,
    writes: row.can_change && writer,
    writer,
    go: onNavigate,
    ask: setOver,
    open: (part) => onNavigate(toAutomation(id, part, base)),
  };
  return <Whole one={one} part={props.part} run={props.run} over={over} />;
}

function Whole({ one, part, run, over }: { one: One; part?: string; run?: string; over: Over }) {
  const { get, set } = useParams(one.currentPath, one.go);
  const turn = useSwitch(one.id);
  const changed = useAutomationsChanged();
  const tabs = tabsOf(one.row, one.can, part);
  const at = tabOf(part, tabs);
  const onSwitch = (on: boolean) => void turn(on).catch(sayStillOff);
  if (get("edit") === "about" && one.can) {
    return (
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <PageHeader backLabel="Back to the automation" onBack={() => set({ edit: null })} title={titleOf(one.row)} />
        <WriteAbout one={one} onDone={() => { changed(); set({ edit: null }); }} />
      </div>
    );
  }
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <Head one={one} onSwitch={onSwitch} />
      <Notices one={one} onSwitch={onSwitch} />
      <PartTabs tabs={tabs} at={at} onTab={(tab) => one.open(partOf(tab))} />
      <PartOf tab={at} part={part} run={run} one={one} onEdit={() => one.go(`${toAutomation(one.id, undefined, one.base)}?edit=about`)} />
      <OverPage over={over ?? (get("run") === "new" && one.can ? "run" : null)} one={one} onClose={() => { one.ask(null); if (get("run")) set({ run: null }); }} />
    </div>
  );
}
