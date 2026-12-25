import { useEffect, useRef, useState } from "react";

import { useRecordedCall, type EventPage } from "@/api/admin/hooks/events";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { formatUser } from "@/lib/formatUser";
import { sayMomentInFull } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { CALLS, callsPath } from "@/pages/dashboard/address";
import { isMissing } from "../words";
import type { Trying } from "./useTrying";

/** The arguments the platform adds are written anew with each run. */
const OWN = ["session_id", "purpose"];

const LINKS = "flex flex-wrap gap-x-4 gap-y-1";

function valuesOf({ event }: EventPage): Record<string, unknown> | null {
  if (!event.parameters || event.arguments_not_kept) return null;
  return Object.fromEntries(Object.entries(event.parameters).filter(([k]) => !OWN.includes(k)));
}

/** Try it, opened from a recorded call: its values are filled in, and nothing runs yet. */
export function FromCall({ id, trying, onHide, go }: { id: string; trying: Trying; onHide: () => void; go: (path: string) => void }) {
  const { data, isError, error, refetch } = useRecordedCall(id);
  const filled = useRef(false);
  const values = data && valuesOf(data);
  // Before anything is drawn from them, so what was typed is not replaced twice.
  const [had] = useState(() => Object.keys(trying.values()).length > 0);
  useEffect(() => {
    if (!values || filled.current) return;
    filled.current = true;
    trying.fill(values, null, had ? "The values of the call are filled in" : undefined);
  });
  const name = useName(data?.person);
  const hide = <Button type="button" variant="link" size="text" onClick={onHide}>Hide this</Button>;
  if (isMissing(error)) return <Note tone="warn" title="The recorded call was not found.">It may have been deleted, or the link is not complete. Fill in the values yourself. {hide}</Note>;
  if (isError) {
    return (
      <Note tone="error" title="The recorded call could not be loaded.">
        <span className={LINKS}><Button type="button" variant="link" size="text" onClick={() => void refetch()}>Try again</Button>{hide}</span>
      </Note>
    );
  }
  if (!data) return <Note title="Reading the values of the call…">They are filled in when they are here.</Note>;
  const who = name || formatUser(data.person) || "somebody";
  const at = sayMomentInFull(new Date(data.at));
  if (!values) return <Note tone="warn" title="The values of this call were not kept.">{who} made it on {at}. Fill in the values yourself. {hide}</Note>;
  return (
    <Note title={`The values come from the call that ${who} made on ${at}.`}>
      It is not run again until you press “Run”.
      <span className={LINKS}><InnerLink inText to={`${callsPath("30d", { event: CALLS })}&open=${encodeURIComponent(id)}`} go={go}>See the call</InnerLink>{hide}</span>
    </Note>
  );
}
