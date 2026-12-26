import type { TestOutcome, TestStep } from "@/api/admin/hooks/connectionHandlers";
import { listed } from "@/lib/peopleWords";
import type { Tone } from "@/lib/status";
import { plural } from "@/lib/values";

// What came of trying a call, in words (#3464).

export const STEPS: Record<TestStep["outcome"], { word: string; tone: Tone }> = {
  allow: { word: "Allows the call", tone: "ok" },
  deny: { word: "Rejects the call", tone: "bad" },
  require_approval: { word: "Requires approval", tone: "warn" },
  error: { word: "Failed", tone: "bad" },
  transformed: { word: "Changes the response", tone: "ok" },
  original: { word: "No changes", tone: "wait" },
};

export const sayStep = (s: TestStep): string => s.error || s.says || "";

type NameOf = (step: { id: string; script: string }) => string;
interface Head { tone: Tone; title: string; lines: string[] }

const quoted = (name: string) => `“${name}”`;

/** The step that decided, and what it said. */
function because(steps: TestStep[], outcomes: TestStep["outcome"][], nameOf: NameOf, then: string): string {
  const by = outcomes.map((o) => steps.find((s) => s.outcome === o)).find(Boolean);
  if (!by) return "";
  return by.outcome === "error" ? `${quoted(nameOf(by))} failed. According to its settings, the call ${then}.` : `${by.says ? `${by.says} ` : ""}Handler: ${quoted(nameOf(by))}.`;
}

function denied(o: TestOutcome, steps: TestStep[], nameOf: NameOf): Head {
  const asks = steps.some((s) => s.outcome === "require_approval");
  const why = o.protected_column ? `The query uses a protected column for something other than displaying it. ${o.reason ?? ""}` : because(steps, ["deny", "error"], nameOf, "is rejected") || (o.reason ?? "");
  return { tone: "bad", title: "The call would be rejected", lines: [why.trim(), asks ? "Another policy requires approval, but one rejection is enough to block the call." : ""] };
}

/** Who can approve it: people by name, and the administrators. */
function sayApprovers(approvers: string[], people: (email: string) => string): string {
  const named = approvers.filter((a) => a !== "administrators").map(people);
  return `${named.length ? `${listed(named)} or an administrator` : "An administrator"} can approve it. The call is not sent before that.`;
}

function runs(o: TestOutcome, steps: TestStep[]): Head {
  if (o.transform_error) return { tone: "bad", title: "The call would be sent, but the response would fail", lines: ["A transform could not change the response. The person receives an error and no data."] };
  const [transforms, watches] = [o.transforms ?? 0, o.watches ?? 0];
  if (steps.length + transforms + watches === 0) return { tone: "ok", title: "No handler applies to this call", lines: ["The call would be sent and the response returned without changes."] };
  return {
    tone: "ok", title: "The call would be sent",
    lines: [
      steps.some((s) => s.kind === "policy") ? "All policies allow the call." : "No policy applies.",
      transforms > 0 ? `${plural(transforms, "transform")} would change the response.` : "",
      watches > 0 ? `${plural(watches, "watch", "watches")} would start a run after the call${o.watched_by?.length ? `: ${listed(o.watched_by.map((w) => w.script))}` : ""}.` : "",
    ],
  };
}

export function headOf(o: TestOutcome, nameOf: NameOf, people: (email: string) => string): Head {
  const steps = o.handlers ?? [];
  const head = o.outcome === "denied" ? denied(o, steps, nameOf)
    : o.outcome === "runs" ? runs({ ...o, watched_by: o.watched_by?.map((w) => ({ ...w, script: nameOf(w) })) }, steps)
      : { tone: "warn" as const, title: "The call would wait for approval", lines: [because(steps, ["require_approval", "error"], nameOf, "waits"), sayApprovers(o.approvers ?? [], people), "Existing approvals are not included in the test."] };
  return { ...head, lines: head.lines.filter(Boolean) };
}
