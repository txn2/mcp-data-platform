import type { TimelineLine, TimelinePart } from "@/api/portal/hooks/projectTimeline";
import { dayHeading } from "@/lib/discussion";
import { sayDate, sayHour } from "@/lib/values";

/** Marks that would end a Markdown link early. */
const safe = (text: string) => text.replace(/([\\[\]])/g, "\\$1");

function said(p: TimelinePart, nameOf: (email: string) => string): string {
  if (p.person) return nameOf(p.person);
  if (p.day) return sayDate(new Date(`${p.day}T12:00:00`));
  if (!p.name) return p.text ?? "";
  const name = `${p.name}${p.detail ? `, ${p.detail}` : ""}`;
  return p.path ? `[${safe(name)}](${new URL(p.path, window.location.origin).href})` : name;
}

function lineText(l: TimelineLine, nameOf: (email: string) => string): string {
  if (l.runs) return `${l.runs.name} ran ${l.runs.runs === 1 ? "once" : `${l.runs.runs} times`}${l.runs.failed ? `, ${l.runs.failed} failed` : ""}`;
  const who = l.actor ? nameOf(l.actor) : "This portal";
  return `${sayHour(new Date(l.at))}, ${who}${l.agent ? " with an assistant" : ""} ${(l.said ?? []).map((p) => said(p, nameOf)).join("")}${l.note ? ` (“${l.note.replace(/\s+/g, " ")}”)` : ""}`;
}

/** A list of changes as Markdown, a heading for each day. */
export function asText(lines: TimelineLine[], names: Record<string, string>): string {
  const now = new Date();
  const nameOf = (email: string) => names[email.toLowerCase()] ?? email;
  let day = "";
  return lines.flatMap((l) => {
    const heading = dayHeading(new Date(l.at), now);
    const head = heading === day ? [] : [...(day ? [""] : []), `**${heading}**`];
    day = heading;
    return [...head, `- ${lineText(l, nameOf)}`];
  }).join("\n");
}
