import { useState } from "react";
import { Zap } from "lucide-react";

import { useHandlersOf, type HandlersOf, type OfHandler } from "@/api/automations/of";
import type { HandlerType } from "@/api/automations/types";
import { DocumentCard } from "@/components/ui/document-parts";
import { LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { useAuthStore } from "@/stores/auth";
import { sayStillOff, useSwitch } from "../page/TurnOff";
import type { One } from "../page/useOne";
import { Few } from "../parts/Few";
import { useOnOff } from "../parts/useOnOff";
import { useParams } from "../parts/useParams";
import { usePeople } from "../parts/useYou";
import { AddMenu } from "./AddMenu";
import { DeleteHandler } from "./DeleteHandler";
import { HandlerForm } from "./forms/HandlerForm";
import { HandlerRow } from "./HandlerRow";
import { GROUP_OF, GROUPS, isGone, isOnCalls, mayOf, switchableOf, type Around, type Group } from "./handlerWords";
import { WaitingVersion } from "./WaitingVersion";

// What starts an automation by itself, or lets it check calls (#3409).

/** So many rows need no headings between them. */
const FEW = 3;
const MANY = 10;
const FIRST = 8;

type Over = { form: HandlerType; now?: OfHandler } | { remove: OfHandler } | null;

const hasTrouble = (h: OfHandler) => Boolean(h.stopped) || h.enabled && Boolean(h.cannot_run || isGone(h) || h.events_not_run || h.versions_not_run);
/** What needs a look stands first, and the rest in the order it was added. */
const inOrder = (list: OfHandler[]) => [...list.filter(hasTrouble), ...list.filter((h) => !hasTrouble(h))];

interface ListProps {
  one: One;
  of: HandlersOf;
  onOver: (over: Over) => void;
}

function useRows({ one, of, onOver }: ListProps) {
  const at = useParams(one.currentPath, one.go);
  const { turn, question, busy } = useOnOff("handler");
  const switchAutomation = useSwitch(one.id);
  const me = useAuthStore((s) => s.user?.email) ?? "";
  const [asked] = useState(() => at.get("open"));
  const open = at.get("open");
  const around: Around = { row: one.row, full: one.full, of };
  const row = (h: OfHandler) => {
    const may = mayOf(h, { admin: one.admin, me, writes: one.writes, add: of.add });
    return (
      <HandlerRow
        key={h.handler}
        handler={h}
        may={may}
        ctx={{ one, asks: of.asks_approval }}
        open={open === h.handler}
        asked={asked === h.handler}
        busy={busy.includes(h.handler)}
        off={!one.full.contract.enabled}
        onOpen={() => at.set({ open: open === h.handler ? null : h.handler })}
        onTurn={(on) => turn([switchableOf(h, around, may)], on)}
        // Nothing but the environment of a webhook can be changed.
        onChange={h.type !== "webhook" || of.environments.length > 1 ? () => onOver({ form: h.type, now: h }) : undefined}
        onDelete={() => onOver({ remove: h })}
        onTurnAutomationOn={() => void switchAutomation(true).catch(sayStillOff)}
      />
    );
  };
  return { row, question, open };
}

function List(props: ListProps) {
  const { row, question, open } = useRows(props);
  const { handlers } = props.of;
  const groups = (Object.keys(GROUPS) as Group[]).map((id) => ({ id, list: inOrder(handlers.filter((h) => GROUP_OF[h.type] === id)) })).filter((g) => g.list.length > 0);
  const named = handlers.length > FEW && groups.length > 1;
  return (
    <>
      {groups.map(({ id, list }) => (
        <section key={id} aria-label={named ? GROUPS[id] : "Handlers"}>
          {named && <h3 className="border-t pt-3 pb-1 text-xs font-semibold text-muted-foreground">{GROUPS[id]}</h3>}
          {/* The one in the address is there, however many there are. */}
          <Few items={list} most={list.length > MANY && !list.slice(FIRST).some((h) => h.handler === open) ? FIRST : list.length}>{(shown) => <ul>{shown.map(row)}</ul>}</Few>
        </section>
      ))}
      {question}
    </>
  );
}

function Contents({ one, of, onOver }: ListProps) {
  const onCalls = of.handlers.some((h) => isOnCalls(h.type));
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <p className="text-xs text-muted-foreground">Each of these is called a handler. {onCalls ? "It starts the automation, or uses it to check or change calls." : "It starts the automation by itself."}</p>
      <WaitingVersion one={one} handlers={of.handlers} />
      <List one={one} of={of} onOver={onOver} />
      {onCalls && !one.admin && <p className="border-t pt-2 text-xs text-muted-foreground">Only administrators can see what these calls contained and what the automation printed for them.</p>}
    </div>
  );
}

/** Everybody whom the handlers name. */
const peopleIn = (of?: HandlersOf) => (of?.handlers ?? []).flatMap((h) => [h.created_by, ...(h.users ?? []), ...(h.approvers ?? []).filter((a) => a.includes("@")), ...(h.recent_failures ?? []).map((f) => f.user)]);

export function HandlersPart({ one: page }: { one: One }) {
  const { data: of, isError, refetch } = useHandlersOf(page.id);
  const nameOf = usePeople(peopleIn(of));
  const one = { ...page, nameOf };
  const [over, setOver] = useState<Over>(null);
  if (!of && isError) return <NotLoaded what="The handlers" still="They still start the automation." onRetry={() => void refetch()} />;
  if (!of) return <DocumentCard title="What starts it"><LoadingRows rows={2} /></DocumentCard>;
  const none = of.handlers.length === 0;
  const close = () => setOver(null);
  return (
    <>
      <DocumentCard title="What starts it" tools={one.writes && <AddMenu of={of} admin={one.admin} onAdd={(o) => setOver({ form: o.type })} />}>
        {none
          ? <Say icon={Zap} title="Nothing starts it automatically">It runs only when a person or an assistant runs it. A handler starts it by itself, for example every Monday at 7:00 AM or when someone sends a form.</Say>
          : <Contents one={one} of={of} onOver={setOver} />}
      </DocumentCard>
      {over && "form" in over && <HandlerForm one={one} of={of} type={over.form} now={over.now} onClose={close} />}
      {over && "remove" in over && <DeleteHandler handler={over.remove} automation={one.id} writes={one.writes} onClose={close} />}
    </>
  );
}
