import type { ReactNode } from "react";

import { useCallsThatFit, type CallsThatFit } from "@/api/admin/hooks/connectionHandlers";
import { useNames } from "@/api/portal/hooks/names";
import { Note } from "@/components/ui/say";
import { listed } from "@/lib/peopleWords";
import { useDebounced } from "@/lib/useDebounced";
import { plural, sayCount } from "@/lib/values";
import { choiceOf, missingIn } from "./draft";
import type { FormProps } from "./HandlerSheet";
import { HANDLER_KINDS, sayConditions, sayWho, someOf } from "./words";

function Fits({ fit, isError }: { fit?: CallsThatFit; isError: boolean }): ReactNode {
  if (isError) return <p className="text-muted-foreground">How many calls it fits could not be counted.</p>;
  if (!fit) return <p className="text-muted-foreground">Counting the calls of the last 7 days…</p>;
  const maybe = fit.not_known > 0 && ` ${plural(fit.not_known, "more call")} may fit: what they sent was not kept.`;
  const part = !fit.all_read && ` Only the newest ${sayCount(fit.calls_read)} calls were looked at.`;
  if (fit.fits === 0) return <p><b>No call of the last 7 days fits.</b> Check the operations and the conditions, if you expected some.{maybe}{part}</p>;
  const most = fit.operations.slice(0, 3).map((o) => `${o.operation} ${sayCount(o.calls)}`);
  return <p>In the last 7 days, this was <b>{plural(fit.fits, "call")}</b> of {plural(fit.people, "person", "people")}{most.length > 1 && `: ${listed(most)}`}.{maybe}{part}</p>;
}

/** Says in one sentence what the form comes to, and how many calls of the last days it fits. */
export function WhatItDoes({ kind, connection, d, calls }: FormProps & { calls: string }) {
  const missing = missingIn(d);
  const choice = choiceOf(d);
  const asked = useDebounced(missing.length === 0 ? JSON.stringify(choice) : "", 400);
  const fit = useCallsThatFit(connection, asked ? JSON.parse(asked) as typeof choice : null);
  const names = useNames(choice.users);
  const { does, when } = HANDLER_KINDS[kind];
  const who = sayWho(choice, (email) => names[email.toLowerCase()] ?? email);
  if (missing.length > 0) return <Note title="What it will do">Choose {listed(missing)}. Then you see it here in one sentence.</Note>;
  return (
    <Note tone={d.who === "all" ? "warn" : "plain"} title="What it will do">
      <p>{does} <b>{choice.operations.length ? someOf(choice.operations, 3) : "every call"}</b> on “{calls}”{sayConditions(choice.conditions)}, for <b>{who === "Everyone" ? "everyone" : who}</b>, {when}.</p>
      {d.who === "all" && <p><b>It works for everyone who uses the connection,</b> also for administrators and automations.</p>}
      <Fits fit={fit.data} isError={fit.isError} />
    </Note>
  );
}
