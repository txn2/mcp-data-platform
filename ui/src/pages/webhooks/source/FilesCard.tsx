import { useState } from "react";

import type { SourcePage } from "@/api/admin/hooks/webhookList";
import type { WebhookAttachmentRepair, WebhookConfig, WebhookSourceDetail } from "@/api/admin/types";
import { Button } from "@/components/ui/button";
import { plural, sayCount, sayDate, sayHour } from "@/lib/values";
import { Known, Part } from "./parts";
import type { FactOf } from "./senderFacts";

const HOUR = 60;
const DAYS_KEPT = 400;

/** "Every hour", "Every 15 minutes": how often the events become a file. */
export const sayEvery = (minutes: number): string => (minutes === HOUR ? "hour" : plural(minutes, "minute").replace(/^1 /, ""));

/** "December 24, 1:00 PM to 2:00 PM": the time whose events are in one file. */
export function sayWindow(start: string, minutes: number): string {
  const [from, to] = [new Date(start), new Date(Date.parse(start) + minutes * 60_000)];
  return `${sayDate(from)}, ${sayHour(from)} to ${sayHour(to)}`;
}

const SEARCH = { full: "Content and details", metadata: "Details only", none: "Not included in search" };

/** What putting the attachments in order did, once (#2836). */
export function sayRepair(r: WebhookAttachmentRepair): string {
  const doubles = r.removed + r.collapsed;
  const parts = [
    r.moved > 0 && `${plural(r.moved, "folder")} moved`,
    doubles > 0 && `${plural(doubles, "duplicate", "duplicates")} removed`,
    r.kept > 0 && `${r.kept} not changed: no matching message found`,
    (r.unmoved ?? 0) > 0 && `${r.unmoved} not moved: a folder with this name already exists`,
    (r.failed ?? 0) > 0 && `${r.failed} could not be moved or deleted`,
  ].filter(Boolean);
  return `Files checked on ${sayDate(new Date(r.repaired_at))}. ${parts.length ? `${parts.join(", ")}.` : "No changes were needed."}`;
}

function sayKept({ compacted_retention_days: days = DAYS_KEPT }: WebhookConfig): string {
  return days === 0 ? "Unlimited" : `${plural(days, "day")}. Older events are deleted`;
}

function factsOf(source: SourcePage, { status, source: { config } }: WebhookSourceDetail): FactOf[] {
  const minutes = config.compact_every_minutes || HOUR;
  return [
    ["New file", `Every ${sayEvery(minutes)}, a few minutes after the period ends`],
    ["Newest file", status.last_compacted_window ? sayWindow(status.last_compacted_window, minutes) : "None"],
    ["Retention", sayKept(config)],
    ["Oldest event", source.last_event_at && status.oldest_window ? sayDate(new Date(status.oldest_window)) : "None"],
  ];
}

function moreOf({ status, source: { config }, attachment_repair: repair }: WebhookSourceDetail): FactOf[] {
  const { raw_retention_days: raw = 1, persona, index } = config;
  return [
    ["Files not created yet", status.pending ? sayCount(status.pending) : "Only the current file"],
    ["Original events kept", `${plural(raw, "day")}`],
    ["Access to the files", persona ? `Persona ${persona}` : "Administrators"],
    ["Search", index ? SEARCH[index] : "Default of the portal"],
    ["Parts of the current file", sayCount(status.segments_open_window)],
    ["Usual number of parts", `Up to ${sayCount(Math.max(1, status.segments_per_window_p95))}`],
    ...(repair ? [["Attachments", sayRepair(repair)] as FactOf] : []),
  ];
}

/** When the events become files, who finds them, and when they are deleted. */
export function FilesCard({ source, detail }: { source: SourcePage; detail: WebhookSourceDetail }) {
  const [more, setMore] = useState(false);
  return (
    <Part title="Files and retention">
      <Known facts={[...factsOf(source, detail), ...(more ? moreOf(detail) : [])]} />
      <div><Button type="button" variant="link" className="px-0" aria-expanded={more} onClick={() => setMore(!more)}>{more ? "Show less" : "Show more"}</Button></div>
    </Part>
  );
}
