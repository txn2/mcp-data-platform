import * as React from "react";
import { Check, X } from "lucide-react";

import { ALWAYS_REFUSED, sayRange, tryAddress, type AddressAnswer } from "@/lib/ruleAddress";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { boxClass } from "./field";
import { CARD, MINOR, RuleHeading } from "./rule-parts";
import { Loading, NotLoaded } from "./say";

const FOLD = 8;

const NAME = "This is a host name. Enter its IP address to check it.";
const INCOMPLETE = "Enter a complete address, such as 203.0.113.7 or 2001:db8::7.";

function Words({ answer }: { answer: AddressAnswer }) {
  if ("unknown" in answer) return answer.unknown === "name" ? NAME : INCOMPLETE;
  if (!answer.refused) return <b>Allowed.</b>;
  if ("range" in answer) return <><b>Blocked.</b> The address is in <code className="font-mono">{answer.range}</code>, added for this portal.</>;
  if ("always" in answer) return <><b>Blocked.</b> The address is in “{answer.always}”, which is always blocked. A feature can allow it in its own list.</>;
  return <><b>Blocked.</b> Host names in this network are blocked. A feature can allow the address in its own list.</>;
}

function Answer({ answer }: { answer: AddressAnswer }) {
  const known = "refused" in answer;
  const Sign = known && !answer.refused ? Check : X;
  return (
    <p className={cn("flex items-start gap-1.5 wrap-anywhere", !known && "text-muted-foreground")}>
      {known && <Sign aria-hidden className={cn("mt-0.5 size-3.5 shrink-0", answer.refused ? "text-muted-foreground" : "text-ok")} />}
      <span className="min-w-0"><Words answer={answer} /></span>
    </p>
  );
}

function Try({ added }: { added: string[] }) {
  const [text, setText] = React.useState("");
  const id = React.useId();
  return (
    <section className="grid gap-2">
      <RuleHeading>Check an address</RuleHeading>
      <input className={cn(boxClass, "font-mono")} aria-label="Address to check" aria-describedby={id} placeholder="203.0.113.7" autoComplete="off" autoCapitalize="off" spellCheck={false} value={text} onChange={(e) => setText(e.target.value)} />
      <div id={id} role="status" className="empty:hidden">{text.trim() && <Answer answer={tryAddress(text, added)} />}</div>
    </section>
  );
}

function Added({ added }: { added: string[] }) {
  const [all, setAll] = React.useState(false);
  return (
    <section className="grid gap-2">
      <RuleHeading count={added.length}>Added for this portal</RuleHeading>
      <div className={CARD}>
        {!added.length && <p className="py-3.5 text-muted-foreground">None added.</p>}
        {added.length > 0 && (
          <ul aria-label="Added for this portal" className="divide-y">
            {added.slice(0, all ? undefined : FOLD).map((range) => (
              <li key={range} className="py-2 wrap-anywhere"><code className="font-mono text-code">{range}</code><div className={MINOR}>{sayRange(range)}</div></li>
            ))}
          </ul>
        )}
        {added.length > FOLD && <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${added.length.toLocaleString("en-US")}`}</Button>}
      </div>
      {added.length > 0 && <p className="text-muted-foreground">These cannot be allowed by any feature.</p>}
    </section>
  );
}

/** The addresses the portal never connects to for somebody, and a way to try one. They are read from the configuration file. */
export function RefusedAddresses({ added, still, load, onAgain }: {
  /** The ranges added in the configuration file. */
  added: string[];
  /** This reader cannot change the file. */
  still?: boolean;
  load?: "loading" | "failed";
  onAgain?: () => void;
}) {
  if (load === "failed") return <NotLoaded what="The addresses" still="The rules still apply." onRetry={onAgain} />;
  if (load) return <Loading />;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
      <p className="text-muted-foreground">The portal never connects to these addresses when it loads content for people, automations, documents or sites.</p>
      <Try added={added} />
      <Added added={added} />
      <section className="grid gap-2">
        <RuleHeading>Always blocked</RuleHeading>
        <ul aria-label="Always blocked" className={cn(CARD, "divide-y")}>
          {ALWAYS_REFUSED.map(({ name, ranges }) => (
            <li key={name} className="py-2 wrap-anywhere">
              {name}
              <div className={MINOR}>{ranges.map((r, i) => <React.Fragment key={r}>{i > 0 && ", "}<code className="font-mono">{r}</code></React.Fragment>)}</div>
            </li>
          ))}
        </ul>
      </section>
      <section className="grid gap-1">
        <RuleHeading>How to change this</RuleHeading>
        <p>{still ? "Set this in the configuration file:" : "Change"} <code className="font-mono">egress.deny_cidrs</code> in the configuration file, then restart the portal.</p>
        <p>Connections set up by administrators are not checked against this list.</p>
      </section>
    </div>
  );
}
