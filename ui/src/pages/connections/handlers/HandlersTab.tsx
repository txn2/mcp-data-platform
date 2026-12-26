import { useState } from "react";
import { Play, Plus, ShieldCheck } from "lucide-react";

import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { useConnectionHandlers, type CallHandlerKind, type ConnectionHandler } from "@/api/admin/hooks/connectionHandlers";
import { useNames } from "@/api/portal/hooks/names";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { sayCount } from "@/lib/values";
import { withCount } from "../parts";
import { pageOf } from "../words";
import { HandlerQuestion } from "./HandlerQuestions";
import { HandlerRow, type Question } from "./HandlerRow";
import { HandlerSheet } from "./HandlerSheet";
import { useHandlerDoing, type HandlerDoing } from "./useDoing";
import { HANDLER_KINDS, KIND_ORDER } from "./words";

const FEW = 8;

function AddHandler({ onAdd, main }: { onAdd: (kind: CallHandlerKind) => void; main?: boolean }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild><Button type="button" variant={main ? "default" : "outline"}><Plus aria-hidden />Add handler…</Button></DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-80">
        {KIND_ORDER.map((kind) => {
          const { one, help, icon: Icon } = HANDLER_KINDS[kind];
          return (
            <DropdownMenuItem key={kind} onSelect={() => onAdd(kind)}>
              <Icon aria-hidden />
              <span className="grid"><span className="first-letter:uppercase">{one}</span><span className="text-xs text-muted-foreground">{help}</span></span>
            </DropdownMenuItem>
          );
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

const needsLook = (h: ConnectionHandler) => h.enabled && Boolean(h.cannot_run || !h.running_version || h.waiting_version || h.stats?.errors);

/** The first few. Those with a trouble come first, but transforms keep their order. */
function shownOf(kind: CallHandlerKind, all: ConnectionHandler[]): ConnectionHandler[] {
  if (kind === "transform") return all.slice(0, FEW);
  return [...all.filter(needsLook), ...all.filter((h) => !needsLook(h))].slice(0, FEW);
}

interface GroupProps {
  kind: CallHandlerKind;
  handlers: ConnectionHandler[];
  connection: string;
  open: string;
  setOpen: (id: string) => void;
  doing: HandlerDoing;
  onAsk: (h: ConnectionHandler, question: Question) => void;
  go: (path: string) => void;
}

function Group({ kind, handlers, connection, open, setOpen, doing, onAsk, go }: GroupProps) {
  const [all, setAll] = useState(false);
  const names = useNames(handlers.flatMap((h) => h.users ?? []));
  const nameOf = (email: string) => names[email.toLowerCase()] ?? email;
  const { many, hint } = HANDLER_KINDS[kind];
  const shown = all || handlers.length <= FEW ? handlers : shownOf(kind, handlers);
  return (
    <SectionCard title={withCount(many, handlers.length)}>
      <p className="text-muted-foreground">{hint}</p>
      <ul aria-label={many}>
        {shown.map((h) => (
          <HandlerRow
            key={h.handler}
            handler={h}
            connection={connection}
            place={kind === "transform" ? { at: handlers.indexOf(h), count: handlers.length, move: (by) => doing.move(handlers, handlers.indexOf(h), by) } : undefined}
            open={open === h.handler}
            busy={doing.busy === h.handler}
            nameOf={nameOf}
            onOpen={() => setOpen(open === h.handler ? "" : h.handler)}
            onAsk={(question) => onAsk(h, question)}
            onTurnOn={() => doing.turn(h, true)}
            go={go}
          />
        ))}
      </ul>
      {handlers.length > FEW && <Button type="button" variant="link" className="-ml-1 px-1" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(handlers.length)}`}</Button>}
    </SectionCard>
  );
}

type Window = { add: CallHandlerKind } | { handler: ConnectionHandler; question: Question };

/** What stands over the page: the form, or a question. */
function Over({ window, doing, onClose, ...rest }: { window: Window; connection: ListedConnection; calls: string; doing: HandlerDoing; go: (path: string) => void; onClose: () => void; onSaved: (id: string) => void }) {
  if ("add" in window) return <HandlerSheet {...rest} kind={window.add} onClose={onClose} />;
  const { handler, question } = window;
  if (question === "change") return <HandlerSheet {...rest} kind={handler.kind} handler={handler} onClose={onClose} />;
  return <HandlerQuestion handler={handler} question={question} doing={doing} onClose={onClose} />;
}

function Head({ onTest, onAdd }: { onTest: () => void; onAdd: (kind: CallHandlerKind) => void }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <p className="min-w-0 flex-[1_1_20rem] text-muted-foreground">Automations that work on the calls of this connection. The numbers are from the last 24 hours.</p>
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" onClick={onTest}><Play aria-hidden />Test a call</Button>
        <AddHandler onAdd={onAdd} />
      </div>
    </div>
  );
}

const Empty = ({ onAdd }: { onAdd: (kind: CallHandlerKind) => void }) =>
  <Say icon={ShieldCheck} title="No handlers on this connection" actions={<AddHandler main onAdd={onAdd} />}>Every call that a persona allows is sent, and people get the answer as it is. A handler is an automation that can refuse a call, change its answer, or run after it.</Say>;

/** The automations that work on the calls of a connection (#3463). */
export function HandlersTab({ connection, go }: { connection: ListedConnection; go: (path: string) => void }) {
  const { data, isError, refetch } = useConnectionHandlers(connection.name);
  const doing = useHandlerDoing(connection.name);
  const [open, setOpen] = useState("");
  const [window, setWindow] = useState<Window | null>(null);
  if (!data) return isError ? <NotLoaded what="The handlers" still="They still work on the calls." onRetry={() => void refetch()} /> : <Loading />;
  // A handler names the connection as its calls do, which may differ from the name in the list.
  const calls = data.connection || connection.name;
  const onAdd = (add: CallHandlerKind) => setWindow({ add });
  const onAsk = (handler: ConnectionHandler, question: Question) => setWindow({ handler, question });
  return (
    <>
      {data.data.length === 0 ? <Empty onAdd={onAdd} /> : <Head onAdd={onAdd} onTest={() => go(pageOf(connection, "test"))} />}
      {KIND_ORDER.map((kind) => {
        const own = data.data.filter((h) => h.kind === kind);
        return own.length > 0 && <Group key={kind} kind={kind} handlers={own} connection={calls} open={open} setOpen={setOpen} doing={doing} go={go} onAsk={onAsk} />;
      })}
      {window && <Over window={window} connection={connection} calls={calls} doing={doing} go={go} onClose={() => setWindow(null)} onSaved={setOpen} />}
    </>
  );
}
