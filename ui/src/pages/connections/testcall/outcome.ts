import type { TestOutcome, TestStep } from "@/api/admin/hooks/connectionHandlers";
import { listed } from "@/lib/peopleWords";
import type { Tone } from "@/lib/status";
import { plural } from "@/lib/values";

// What came of trying a call, in words (#3464).

export const STEPS: Record<TestStep["outcome"], { word: string; tone: Tone }> = {
  allow: { word: "Lets it through", tone: "ok" },
  deny: { word: "Refuses it", tone: "bad" },
  require_approval: { word: "Asks for approval", tone: "warn" },
  error: { word: "Failed", tone: "bad" },
  transformed: { word: "Changes the answer", tone: "ok" },
  original: { word: "Changes nothing", tone: "wait" },
};

export const sayStep = (s: TestStep): string => s.error || s.says || "";

type NameOf = (step: { id: string; script: string }) => string;
interface Head { tone: Tone; title: string; lines: string[] }

const quoted = (name: string) => `“${name}”`;

/** The step that decided, and what it said. */
function because(steps: TestStep[], outcomes: TestStep["outcome"][], nameOf: NameOf, then: string): string {
  const by = outcomes.map((o) => steps.find((s) => s.outcome === o)).find(Boolean);
  if (!by) return "";
  return by.outcome === "error" ? `${quoted(nameOf(by))} failed, and its settings say that the call ${then} then.` : `${by.says ? `${by.says} ` : ""}${quoted(nameOf(by))} says so.`;
}

function denied(o: TestOutcome, steps: TestStep[], nameOf: NameOf): Head {
  const asks = steps.some((s) => s.outcome === "require_approval");
  const why = o.protected_column ? `The query uses a protected column in another way than to show it. ${o.reason ?? ""}` : because(steps, ["deny", "error"], nameOf, "is refused") || (o.reason ?? "");
  return { tone: "bad", title: "The call would be refused", lines: [why.trim(), asks ? "Another policy asks for approval. That does not help: one refusal is enough." : ""] };
}

/** Who can approve it: people by name, and the administrators. */
function sayApprovers(approvers: string[], people: (email: string) => string): string {
  const named = approvers.filter((a) => a !== "administrators").map(people);
  return `${named.length ? `${listed(named)} or an administrator` : "An administrator"} can approve it. Nothing is sent before.`;
}

function runs(o: TestOutcome, steps: TestStep[]): Head {
  if (o.transform_error) return { tone: "bad", title: "The call would be sent, and then fail", lines: ["A transform could not change the answer. The person gets no data."] };
  const [transforms, watches] = [o.transforms ?? 0, o.watches ?? 0];
  if (steps.length + transforms + watches === 0) return { tone: "ok", title: "No handler works on this call", lines: ["It would be sent as it is, and the person gets the answer as it is."] };
  return {
    tone: "ok", title: "The call would be sent",
    lines: [
      steps.some((s) => s.kind === "policy") ? "Every policy lets it through." : "No policy checks it.",
      transforms > 0 ? `${plural(transforms, "transform")} would work on the answer.` : "",
      watches > 0 ? `${plural(watches, "watch", "watches")} would start a run after it${o.watched_by?.length ? `: ${listed(o.watched_by.map((w) => w.script))}` : ""}.` : "",
    ],
  };
}

export function headOf(o: TestOutcome, nameOf: NameOf, people: (email: string) => string): Head {
  const steps = o.handlers ?? [];
  const head = o.outcome === "denied" ? denied(o, steps, nameOf)
    : o.outcome === "runs" ? runs({ ...o, watched_by: o.watched_by?.map((w) => ({ ...w, script: nameOf(w) })) }, steps)
      : { tone: "warn" as const, title: "The call would wait for approval", lines: [because(steps, ["require_approval", "error"], nameOf, "waits"), sayApprovers(o.approvers ?? [], people), "Approvals that were given in advance are not looked at."] };
  return { ...head, lines: head.lines.filter(Boolean) };
}
