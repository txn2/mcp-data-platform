import { ArrowUpRight, Ban, Copy, Globe, Play } from "lucide-react";

import type { Access, Endpoint, useEndpoints } from "@/api/automations/endpoints";
import type { ListColumn, ListFilter, ListRow } from "@/components/ui/list";
import { StatusMark } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { Quiet } from "../parts/cells";
import type { Switchable } from "../parts/useOnOff";
import { ADMIN, linkTo, toAutomation, toEndpoint } from "../routes";
import { quoted, titleOf, type Navigate } from "../words";
import { ACCESS, addressOf, METHODS, sayTime, sayWho, shareOf } from "./endpointWords";

type Names = (email: string) => string;

const count = (n: number) => (n ? sayCount(n) : <Quiet>0</Quiet>);
export const Open = ({ access }: { access: Access }) => (access === "public" ? <span className="inline-flex min-w-0 items-center gap-1.5 text-warn"><Globe aria-hidden className="size-3.5 shrink-0" />{ACCESS.public.name}</span> : <>{ACCESS[access].name}</>);

const Who = ({ of }: { of: Endpoint }) => (
  <span className="grid min-w-0 whitespace-normal">
    <Open access={of.access} />
    {sayWho(of) && <span className="text-xs wrap-anywhere text-muted-foreground">{sayWho(of)}</span>}
  </span>
);

export const columnsOf = (nameOf: Names): ListColumn<Endpoint>[] => [
  { id: "access", label: "Who can call it", text: (e) => [ACCESS[e.access].name, sayWho(e)].join(" "), cell: (e) => <Who of={e} />, width: 200, order: "text" },
  { id: "requests", label: "Requests", text: (e) => sayCount(e.requests), cell: (e) => count(e.requests), width: 88, order: "amount", number: true },
  { id: "failed", label: "Failures", text: (e) => sayCount(e.failed), cell: (e) => (e.failed ? <><span className="text-destructive">{sayCount(e.failed)}</span> <Quiet>{shareOf(e)}</Quiet></> : count(0)), width: 108, order: "amount", number: true },
  { id: "refused", label: "Refused", text: (e) => sayCount(e.refused), cell: (e) => count(e.refused), width: 82, order: "amount", number: true },
  { id: "automation", label: "Automation", text: (e) => titleOf(e.automation), width: 170, order: "text" },
  { id: "state", label: "State", text: (e) => (e.enabled ? "On" : "Off"), cell: (e) => (e.enabled ? "On" : <Quiet>Off</Quiet>), width: 70, order: "text" },
  { id: "most_ms", label: "95% within", text: (e) => sayTime(e.most_ms), cell: (e) => (e.most_ms === undefined ? <Quiet>None</Quiet> : sayTime(e.most_ms)), width: 100, order: "amount", number: true },
  { id: "last", label: "Last request", text: (e) => (e.last_at ? sayWhen(new Date(e.last_at)) : "None"), cell: (e) => (e.last_at ? <When at={e.last_at} /> : <Quiet>None</Quiet>), width: 112, order: "time" },
  { id: "owner", label: "Owner", text: (e) => nameOf(e.automation.owner), width: 120, order: "text" },
  { id: "methods", label: "Methods", text: (e) => e.methods.join(", "), width: 110, hidden: true },
];

const sayUsed = (e: Endpoint, period: string) =>
  e.requests ? `It had ${plural(e.requests, "request")} in the ${period.toLowerCase()}.${e.last_at ? ` The last one came ${sayWhen(new Date(e.last_at))}.` : ""}` : `It had no requests in the ${period.toLowerCase()}.`;

export const switchable = (e: Endpoint, period: string): Switchable => ({ id: e.id, type: e.form ? "form" : "endpoint", automation: e.automation, what: addressOf(e), on: e.enabled, used: sayUsed(e, period) });

/** What the numbers of one say on a phone. */
const numbers = (e: Endpoint) => [
  e.requests ? plural(e.requests, "request") : "No requests",
  e.failed > 0 && <span key="failed" className="text-destructive">{plural(e.failed, "failure")}, {shareOf(e)}</span>,
  e.refused > 0 && `${sayCount(e.refused)} refused`,
];

export function rowOf(e: Endpoint, { go, turn, period }: { go: Navigate; turn: (list: Switchable[], on: boolean) => void; period: string }): ListRow {
  const to = toEndpoint(e.name);
  return {
    id: e.id,
    name: addressOf(e),
    href: linkTo(to),
    onOpen: () => go(to),
    line: [
      <Open key="access" access={e.access} />,
      !e.enabled && <span key="off"><StatusMark tone="off" className="mr-1.5" />Off</span>,
      ...numbers(e),
      `Runs ${quoted(titleOf(e.automation), 70)}`,
    ].filter(Boolean),
    actions: [
      [
        { id: "address", label: "Copy the address", icon: Copy, onSelect: () => copyText(e.url, "The address") },
        { id: "automation", label: "Open the automation", icon: ArrowUpRight, onSelect: () => go(toAutomation(e.automation.id, undefined, ADMIN)) },
      ],
      [e.enabled ? { id: "off", label: "Turn off…", icon: Ban, onSelect: () => turn([switchable(e, period)], false) } : { id: "on", label: "Turn on", icon: Play, onSelect: () => turn([switchable(e, period)], true) }],
    ],
  };
}

const HOW: Record<string, string> = { all_failed: "All failed", some_failed: "Some failed", none_failed: "None failed", none: "No requests", refused: "Some refused" };
const REFUSED = "Turned away before the automation starts, for example because the caller has no permission or sends too many";

export function filtersOf({ choices }: Pick<ReturnType<typeof useEndpoints>, "choices">): ListFilter[] {
  const place = METHODS.map((m) => m.value);
  return [
    { id: "access", label: "Who can call it", options: choices("access", (v) => ACCESS[v as Access]?.name).map((o) => ({ ...o, help: ACCESS[o.value as Access]?.help })) },
    { id: "state", label: "State", options: choices("state", (v) => (v === "on" ? "On" : "Off")) },
    { id: "owner", label: "Owner", options: choices("owner") },
    { id: "requests", label: "Requests", options: choices("requests", (v) => HOW[v]).map((o) => (o.value === "refused" ? { ...o, help: REFUSED } : o)) },
    { id: "method", label: "Method", options: choices("method").sort((a, b) => place.indexOf(a.value) - place.indexOf(b.value)) },
  ];
}
