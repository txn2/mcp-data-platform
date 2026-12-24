import * as React from "react";
import { Check, X } from "lucide-react";

import { ALWAYS_REFUSED, sayRange, tryAddress, type AddressAnswer } from "@/lib/ruleAddress";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { boxClass } from "./field";
import { CARD, MINOR, RuleHeading } from "./rule-parts";
import { Loading, NotLoaded } from "./say";

const FOLD = 8;

const NAME = "This is a name. The portal looks up its address each time and checks that one. Type the address to try it.";
const INCOMPLETE = "This is not a whole address yet. Write it like 203.0.113.7 or 2001:db8::7.";

function Words({ answer }: { answer: AddressAnswer }) {
  if ("unknown" in answer) return answer.unknown === "name" ? NAME : INCOMPLETE;
  if (!answer.refused) return <b>Not refused.</b>;
  if ("range" in answer) return <><b>Refused.</b> It is in <code className="font-mono">{answer.range}</code>, added for this portal.</>;
  if ("always" in answer) return <><b>Refused.</b> {answer.always}, always refused. A feature’s own list can let it through.</>;
  return <><b>Refused.</b> Names inside this network are refused by name. A feature’s own list can let one through when it holds its address.</>;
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
      <RuleHeading>Try an address</RuleHeading>
      <input className={cn(boxClass, "font-mono")} aria-label="Address to try" aria-describedby={id} placeholder="203.0.113.7" autoComplete="off" autoCapitalize="off" spellCheck={false} value={text} onChange={(e) => setText(e.target.value)} />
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
      {added.length > 0 && <p className="text-muted-foreground">No feature can let these through.</p>}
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
  if (load === "failed") return <NotLoaded what="The addresses" still="They still apply." onRetry={onAgain} />;
  if (load) return <Loading />;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
      <p className="text-muted-foreground">When the portal fetches something that a person, an automation, a document or a site asked for, it never connects to these addresses.</p>
      <Try added={added} />
      <Added added={added} />
      <section className="grid gap-2">
        <RuleHeading>Always refused</RuleHeading>
        <ul aria-label="Always refused" className={cn(CARD, "divide-y")}>
          {ALWAYS_REFUSED.map(({ name, ranges }) => (
            <li key={name} className="py-2 wrap-anywhere">
              {name}
              <div className={MINOR}>{ranges.map((r, i) => <React.Fragment key={r}>{i > 0 && ", "}<code className="font-mono">{r}</code></React.Fragment>)}</div>
            </li>
          ))}
        </ul>
      </section>
      <section className="grid gap-1">
        <RuleHeading>Changing this</RuleHeading>
        <p>{still ? "Someone who runs this portal can change it:" : "Change"} <code className="font-mono">egress.deny_cidrs</code> in the configuration file, then restart.</p>
        <p>Connections an administrator sets up are not checked against this list.</p>
      </section>
    </div>
  );
}
