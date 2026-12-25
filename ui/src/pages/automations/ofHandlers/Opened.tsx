import type { OfHandler } from "@/api/automations/of";
import { Button } from "@/components/ui/button";
import { Fact, Facts, ItemLink, When } from "@/components/ui/values";
import { useHere } from "@/lib/scheduleHere";
import { sayCount } from "@/lib/values";
import type { One } from "../page/useOne";
import { linkTo, toAutomation, toEndpoint } from "../routes";
import { Address, OnWebsite } from "./Address";
import { added, FACTS_OF, type Ctx, type Row } from "./facts";
import { FailedCalls, FailedRequests } from "./Failures";
import { isOnCalls, kindName, lastOf, sayNextRun, startsRuns, type May } from "./handlerWords";
import { Source } from "./Source";
import { SaysWhatItDoes } from "./SaysWhatItDoes";

const answers = (h: OfHandler) => h.type === "form" || h.type === "endpoint";

/** Where its runs or its calls are listed. */
export function activityOf(h: OfHandler, { id, base, admin }: One): string | undefined {
  if (startsRuns(h.type)) return `${toAutomation(id, "runs", base)}?${new URLSearchParams({ "f.handler": h.handler })}`;
  if (!admin) return undefined;
  return answers(h) ? toEndpoint(h.endpoint ?? "") : `/admin/calls?${new URLSearchParams({ "f.handler": h.handler })}`;
}

export const activityName = (h: OfHandler): string => (startsRuns(h.type) ? "Show its runs" : answers(h) ? "Requests and charts" : "Show its calls");

function sayVersion(h: OfHandler, { row }: One): string {
  if (!isOnCalls(h.type)) return h.environment ? "The one that is released there" : sayCount(row.version);
  return h.running_version ? `${sayCount(h.running_version)}, the last one that an administrator approved` : "None is approved yet";
}

function sayLast(h: OfHandler): Row {
  const last = lastOf(h);
  const runs = startsRuns(h.type);
  return [runs ? "Last started it" : "Last call", last ? <When key="last" at={last} /> : runs ? "Never" : "None yet"];
}

function sayUse({ type, runs, calls }: OfHandler): Row {
  if (startsRuns(type)) return ["Runs so far", sayCount(runs?.total ?? 0)];
  return calls ? [`Calls in the last ${calls.days === 1 ? "day" : `${calls.days} days`}`, sayCount(calls.total)] : ["Calls", undefined];
}

/** What there is to say of every kind, around what is said of its own. */
const rowsOf = (h: OfHandler, ctx: Ctx, nextRun: string): Row[] => [
  ["Next run", h.type === "schedule" && h.enabled && !h.cannot_run && nextRun],
  sayLast(h),
  ...FACTS_OF[h.type](h, ctx),
  ["Environment", h.environment && `${h.environment}. It uses the version, connections and secrets of this environment.`],
  ["Version of the automation", sayVersion(h, ctx.one)],
  sayUse(h),
  added(h),
];

function Integration({ one }: { one: One }) {
  const to = "/admin/settings/integrations";
  return (
    <>
      <p>An administrator chose this automation for this task in Settings, Integrations. It is changed there.</p>
      {one.admin && <div><ItemLink name="Change it in Settings" href={linkTo(to)} onOpen={() => one.go(to)} /></div>}
    </>
  );
}

interface Props {
  handler: OfHandler;
  may: May;
  ctx: Ctx;
  onChange?: () => void;
}

const none = () => undefined;

function Buttons({ handler: h, may, ctx: { one }, onChange }: Props) {
  const to = activityOf(h, one);
  const used = Boolean(h.runs?.total ?? h.calls?.total);
  return (
    <div className="flex flex-wrap gap-2 empty:hidden">
      {may.change && onChange && <Button type="button" variant="outline" onClick={onChange}>{h.type === "webhook" ? "Move…" : "Change…"}</Button>}
      {to && used && <Button type="button" variant="outline" onClick={() => one.go(to)}>{activityName(h)}</Button>}
    </div>
  );
}

/** What failed, for the kinds that answer somebody. */
function Failed({ handler: h, one }: { handler: OfHandler; one: One }) {
  if (answers(h)) return <FailedRequests handler={h} />;
  const read = one.admin && (h.type === "policy" || h.type === "transform");
  return read ? <FailedCalls automation={one.id} handler={h} nameOf={one.nameOf} /> : null;
}

function sayRights(h: OfHandler, may: May): string {
  if (may.change) return "";
  if (!may.off) return `Only an administrator can change this ${kindName(h.type)}.`;
  return h.type === "data" ? "You do not own this file. You can turn this off or delete it. Only the owner of the file or an administrator can change it or turn it on." : "";
}

/** The rest of what there is to say about one handler, under its row. */
export function Opened(props: Props) {
  const { handler: h, may, ctx, onChange = none } = props;
  const here = useHere();
  const { one } = ctx;
  if (h.type === "integration") return <Integration one={one} />;
  const rights = sayRights(h, may);
  return (
    <>
      {answers(h) && <Address one={one} handler={h} onChange={onChange} />}
      {isOnCalls(h.type) && <SaysWhatItDoes handler={h} nameOf={one.nameOf} />}
      <Facts>{rowsOf(h, ctx, sayNextRun(h, here)).filter(([, value]) => value).map(([label, value]) => <Fact key={label} label={label}>{value}</Fact>)}</Facts>
      {h.type === "webhook" && h.event_source && <Source one={one} handler={h} />}
      <Buttons {...props} />
      {h.type === "form" && <OnWebsite handler={h} may={may.change} onChange={onChange} />}
      <Failed handler={h} one={one} />
      {rights && <p className="text-xs text-muted-foreground">{rights}</p>}
    </>
  );
}
