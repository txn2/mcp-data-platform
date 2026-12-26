import { Lock } from "lucide-react";

import { SwitchField } from "@/components/ui/choice-field";
import { NumberField } from "@/components/ui/quantity-field";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { plural } from "@/lib/values";
import { GoTo } from "../section/go";
import type { SectionPlan } from "../section/meet";
import { PLACES } from "../section/places";
import { Beside, Lines, Section } from "../section/Section";
import { useSection } from "../section/useSection";

interface Form {
  reveal_names: boolean;
  expire_days: number | null;
}

interface Facts {
  /** Requests that nobody has answered, over all items. */
  waiting: number;
}

const PLAN: SectionPlan<Partial<Form>, Form, Facts> = {
  id: "access-requests",
  path: "/settings/access-requests",
  fields: [
    { id: "reveal_names", label: "Show the name of the item" },
    { id: "expire_days", label: "A request ends after", say: (n: number | null) => (n === null ? "empty" : plural(n, "day")) },
  ],
  read: (s) => ({ reveal_names: s.reveal_names ?? false, expire_days: s.expire_days ?? null }),
  write: (f) => f,
};

const ALWAYS = [
  { id: "times", title: "A person can ask 3 times in a day for the same item." },
  { id: "long", title: "The message can have up to 1,000 characters." },
];

export function AccessRequests() {
  const s = useSection(PLAN);
  return (
    <Section
      of={s}
      title="Access requests"
      about="When someone opens a link to an item that is not shared with them, they can ask its owner for access."
      works="Changes count for the next request. Requests that are made already keep their days"
      side={
        <>
          <Beside title="Waiting now" failed={s.factsFailed}>
            <p>{s.facts?.waiting ? `${plural(s.facts.waiting, "request waits", "requests wait")} for an answer.` : "No request waits for an answer."}</p>
            <p className="text-xs text-muted-foreground">The owner of an item or an administrator can answer, in the Inbox or under Share on the item.</p>
            <div><GoTo to={PLACES.inbox} variant="outline">Open the Inbox</GoTo></div>
          </Beside>
          <Beside title="Always the same"><Lines lines={ALWAYS} /></Beside>
        </>
      }
    >
      {(form) => (
        <SettingsGroup>
          <Setting {...s.setting("reveal_names")} wide>
            <SwitchField {...s.on("reveal_names")} help="When this is on, anyone who signs in and has the link learns the name, even of a private item. When it is off, they see only who owns it." />
            <Seen named={form.reveal_names} />
          </Setting>
          <Setting {...s.setting("expire_days")}>
            <NumberField {...s.on("expire_days")} required min={1} max={365} example="14" unit="days" help="If nobody has answered by then, the person can ask again. From 1 to 365 days." />
          </Setting>
        </SettingsGroup>
      )}
    </Section>
  );
}

/** A picture of the page that somebody without access gets. Nothing in it can be pressed. */
function Seen({ named }: { named: boolean }) {
  return (
    <figure className="grid max-w-90 gap-1.5 pt-1">
      <figcaption className="text-xs text-muted-foreground">What the person sees</figcaption>
      <div className="grid justify-items-center gap-2 rounded-lg border bg-background p-4 text-center">
        <Lock aria-hidden className="size-4.5" />
        <b>{named ? "Store closures 2027" : "You do not have access to this item"}</b>
        <span className="text-xs text-muted-foreground">Owned by dana.kim@example.com</span>
        <span aria-hidden className="w-full rounded-md border bg-card px-2.5 py-1.5 text-left text-xs text-muted-foreground">Message (optional)</span>
        <span aria-hidden className="rounded-md bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground">Request access</span>
      </div>
    </figure>
  );
}
