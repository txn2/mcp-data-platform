import * as React from "react";
import { Mail, Send, User } from "lucide-react";

import { useDeliveries, useDelivery, type DeliveriesAnswer, type Delivery, type DeliveryStatus } from "@/api/admin/hooks/deliveries";
import { useListViews } from "@/api/portal/hooks/listViews";
import { ListPage, type ListColumn, type ListFilter as Filter, type ListRow } from "@/components/ui/list";
import { dayColumn } from "@/components/ui/list-days";
import type { ListView } from "@/components/ui/list-views";
import { Status } from "@/components/ui/status";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { useSelection } from "@/lib/useSelection";
import { plural, sayDateAndHour } from "@/lib/values";
import type { TabProps } from "../DashboardPage";
import { MessageSheet } from "./MessageSheet";
import { BatchNote, Trouble } from "./Notes";
import { SendAgain, type Again } from "./SendAgain";
import { KINDS, sayWhat, STATUS } from "./words";

const MOST = 500;
const only = (filters: ListState["filters"]): ListState => ({ ...EMPTY_LIST, filters });

const READY: ListView[] = [
  { id: "failed", name: "Failed", look: only({ st: ["failed"] }) },
  { id: "waiting", name: "Waiting", look: only({ st: ["pending"] }) },
  { id: "channels", name: "Messages to channels", look: only({ kind: ["channel"] }) },
];

const StatusOf = ({ d: { status } }: { d: Delivery }) => <Status word={STATUS[status].word} tone={STATUS[status].tone} />;

function columnsOf(toOf: (d: Delivery) => string, mail: DeliveriesAnswer["mail_server"]): ListColumn<Delivery>[] {
  return [
    dayColumn("at", "When", (d) => d.created_at),
    { id: "st", label: "Status", text: (d) => STATUS[d.status].word, cell: (d) => <StatusOf d={d} />, width: 96, order: "text" },
    { id: "to", label: "To", text: toOf, width: 180, order: "text" },
    { id: "why", label: "What happened", text: (d) => sayWhat(d, mail), width: 250, order: "text" },
    { id: "kind", label: "Kind", text: (d) => d.kind_name, width: 136, order: "text" },
    { id: "ch", label: "Channel", text: (d) => d.channel || "None", width: 140, order: "text", hidden: true },
    { id: "tries", label: "Tries", text: (d) => plural(d.tries, "try", "tries"), width: 84, order: "amount", number: true, hidden: true },
    { id: "sent", label: "Sent", text: (d) => (d.sent_at ? sayDateAndHour(new Date(d.sent_at)) : "Not sent"), width: 150, order: "time", hidden: true },
  ];
}

const NOTHING: DeliveriesAnswer = { reasons: [], mail_server: "ready", kept_days_people: 0, kept_days_channels: 0, most_tries: 5 };

function filtersOf(choices: ReturnType<typeof useDeliveries>["choices"], batch: string | undefined): Filter[] {
  return [
    { id: "at", label: "When", kind: "days", options: choices("at") },
    { id: "st", label: "Status", options: choices("st").map((o) => ({ ...o, help: STATUS[o.value as DeliveryStatus]?.help })) },
    { id: "to", label: "To", options: choices("to") },
    { id: "kind", label: "Kind", options: choices("kind").map((o) => ({ ...o, help: KINDS[o.value] })) },
    { id: "why", label: "Why it was not sent", options: choices("why") },
    { id: "ch", label: "Channel", options: choices("ch") },
    ...(batch ? [{ id: "batch", label: "Sent again", options: [{ value: batch, label: "Together" }] }] : []),
  ];
}

const sayKept = ({ kept_days_people: people, kept_days_channels: channels }: DeliveriesAnswer) =>
  people > 0 && channels > 0 ? `Messages to people are kept for ${plural(people, "day")}, messages to channels for ${plural(channels, "day")}.` : undefined;

/** What became of every email and every message to a channel (#3440). */
export function DeliveryTab({ currentPath, onNavigate }: TabProps) {
  const [state, onState, open] = useListAddress(currentPath, onNavigate);
  const list = useDeliveries(state);
  const one = useDelivery(state, open, list);
  const views = useListViews("deliveries", READY);
  const selection = useSelection(list.rows, (d) => d.id);
  const [again, setAgain] = React.useState<Again | null>(null);
  const [batch, setBatch] = React.useState<string>();
  const answer: DeliveriesAnswer = list.query.data ?? NOTHING;
  const { mail_server: mail } = answer;
  const toOf = (d: Delivery) => (d.to ? list.nameOf(d.to) : `Channel ${d.channel ?? ""}`);
  const capped = answer.capped;

  const rowOf = (d: Delivery): ListRow => ({
    id: d.id,
    name: d.subject,
    href: open.href(d.id),
    onOpen: () => open.onOpen(d.id),
    line: [<StatusOf key="st" d={d} />, toOf(d), sayWhat(d, mail)],
    only: d.to ? [{ filter: "to", value: d.to, label: "Only messages to this person", icon: User }] : [],
    actions: d.status === "failed" ? [[{ id: "again", label: "Send again…", icon: Send, reason: d.can_resend ? undefined : d.why_not, onSelect: () => setAgain({ items: [d] }) }]] : [],
  });

  return (
    <>
      <ListPage
        {...list}
        within="tab"
        title="Delivery history"
        nouns={["message", "messages"]}
        icon={Mail}
        intro={sayKept(answer)}
        state={state}
        onState={onState}
        startSort={{ key: "at", dir: "desc" }}
        nameLabel="Subject"
        ranked={false}
        nameSorts={false}
        atLeast={capped}
        allAtLeast={capped || (list.all ?? 0) >= 10_000}
        columns={columnsOf(toOf, mail)}
        rowOf={rowOf}
        open={open.id}
        wraps
        filters={filtersOf(list.choices, state.filters.batch?.[0])}
        searchLabel="Search by person, subject, channel or error"
        views={views}
        selection={{ ids: selection.ids, onChange: selection.onChange, max: MOST, actions: [[{ id: "again", label: "Send again…", icon: Send, onSelect: () => setAgain({ items: selection.items }) }]] }}
        notes={(
          <div className="grid gap-2">
            {batch && <BatchNote batch={batch} mostTries={answer.most_tries} onHide={() => setBatch(undefined)} onWaiting={() => onState(only({ batch: [batch], st: ["pending"] }))} />}
            <Trouble answer={answer} why={state.filters.why?.[0]} onShow={(reason) => onState(only({ why: [reason] }))} onSend={(reason) => setAgain({ reason })} onNavigate={onNavigate} />
          </div>
        )}
        empty="When the platform sends an email or posts to a channel, it is listed here."
      />
      {open.id && <MessageSheet {...one} id={open.id} answer={answer} onSend={(d) => setAgain({ items: [d] })} onNavigate={onNavigate} />}
      {again && (
        <SendAgain
          again={again}
          nameOf={list.nameOf}
          onClose={() => setAgain(null)}
          onSent={(sent) => { setBatch(sent); selection.clear(); }}
          onFailed={() => { setAgain(null); selection.clear(); onState(only({ st: ["failed"] })); }}
        />
      )}
    </>
  );
}
