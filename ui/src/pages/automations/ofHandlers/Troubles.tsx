import type { ReactNode } from "react";

import type { NotRun, OfHandler } from "@/api/automations/of";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { ItemLink, When } from "@/components/ui/values";
import { plural, sayCount } from "@/lib/values";
import { linkTo } from "../routes";
import type { Navigate } from "../words";
import { isGone, kindName, lastOf, type May } from "./handlerWords";

// Why a handler starts nothing, under its row (#3409).

interface Props {
  handler: OfHandler;
  may: May;
  admin: boolean;
  /** The automation itself is turned off. */
  off: boolean;
  go: Navigate;
  onChange: () => void;
  onDelete: () => void;
  onTurnAutomationOn: () => void;
}

const said = (text: string) => `${text.charAt(0).toUpperCase()}${text.slice(1)}${/[.!?]$/.test(text) ? "" : "."}`;

/** The page with what came in: the source of the events, or the versions of the file. */
function whereOf(h: OfHandler, admin: boolean): string | undefined {
  if (h.type === "webhook") return admin ? `/admin/webhooks/${encodeURIComponent(h.event_source ?? "")}` : undefined;
  return h.file_now && `${h.file_now.kind === "asset" ? "/assets" : "/resources"}/${encodeURIComponent(h.file_now.id)}`;
}

function Missed({ handler: h, of, admin, go }: { handler: OfHandler; of: NotRun; admin: boolean; go: Navigate }) {
  const version = h.type === "data";
  const at = of.received_at ?? of.at;
  const to = whereOf(h, admin);
  return (
    <Note tone="warn" title={`${plural(of.count, version ? "version" : "event")} did not start it.`}>
      The last one {of.version ? `was version ${sayCount(of.version)}, ` : "came "}{at && <When at={at} />}. <span className="wrap-anywhere">{said(of.reason)}</span>{" "}
      {to && <ItemLink name={version ? "Show the versions" : "Show the events"} href={linkTo(to)} onOpen={() => go(to)} />}
    </Note>
  );
}

/** What the reader can do about it. */
function Fix({ handler: h, may, off, onChange, onDelete, onTurnAutomationOn }: Props) {
  const button = (label: string, act: () => void): ReactNode => <Button type="button" variant="link" className="px-0" onClick={act}>{label}</Button>;
  if (isGone(h)) return may.remove ? button("Delete it…", onDelete) : null;
  if (off) return button("Turn the automation on again", onTurnAutomationOn);
  return h.type === "schedule" && may.change ? button("Change the schedule…", onChange) : null;
}

function Cannot(props: Props) {
  const { handler: h, off } = props;
  const last = h.type === "schedule" ? lastOf(h) : undefined;
  return (
    <Note tone="error" title={isGone(h) ? "Nothing starts this automation." : `The ${kindName(h.type)} cannot start the automation.`}>
      <span className="wrap-anywhere">{off ? "The automation is turned off." : said(h.cannot_run ?? "It was deleted")}</span>{last && <> It last started it <When at={last} />.</>}{" "}
      <Fix {...props} />
    </Note>
  );
}

/** What stops it, or needs a look. One that somebody turned off needs nothing. */
export function Troubles(props: Props) {
  const { handler: h, off } = props;
  if (h.stopped) return <Note tone="error" title="It does not start the automation any more."><span className="wrap-anywhere">{h.stopped}</span></Note>;
  if (!h.enabled || h.type === "integration") return null;
  if (off || h.cannot_run || isGone(h)) return <Cannot {...props} />;
  const missed = h.events_not_run ?? h.versions_not_run;
  return missed ? <Missed {...props} of={missed} /> : null;
}
