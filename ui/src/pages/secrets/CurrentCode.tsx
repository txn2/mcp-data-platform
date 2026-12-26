import * as React from "react";

import { useReadCode, type SecretDetails } from "@/api/admin/hooks/secrets";
import { Button } from "@/components/ui/button";
import { SideFact } from "@/components/ui/detail-fact";
import { sayCodes } from "@/lib/setupKey";
import { plural } from "@/lib/values";

/** "287 082", as an authenticator app writes it. */
const inHalves = (code: string) => `${code.slice(0, code.length / 2)} ${code.slice(code.length / 2)}`;

/** Counts down from the moment a code was read. */
function useSecondsLeft(read?: { seconds_left: number }, at?: number) {
  const [now, setNow] = React.useState(() => Date.now());
  const ends = read && at ? at + read.seconds_left * 1000 : 0;
  const over = now >= ends;
  React.useEffect(() => {
    if (!ends) return;
    setNow(Date.now());
    const tick = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(tick);
  }, [ends]);
  return over ? 0 : Math.ceil((ends - now) / 1000);
}

/** The code of the moment, to compare with an authenticator app. It is read only when somebody asks. */
export function CurrentCode({ s }: { s: SecretDetails }) {
  const read = useReadCode();
  const [at, setAt] = React.useState<number>();
  const left = useSecondsLeft(read.data, at);
  const show = () => read.mutate(s.name, { onSuccess: () => setAt(Date.now()) });
  return (
    <>
      {s.totp && <SideFact label="One-time code">{sayCodes({ ...s.totp, seconds: s.totp.period })}</SideFact>}
      {read.data && (
        <div>
          <b role="status" className="text-lg tabular-nums">{left > 0 ? inHalves(read.data.code) : "This code has expired"}</b>
          {left > 0 && <span className="ml-2 text-muted-foreground">valid for {plural(left, "more second")}</span>}
        </div>
      )}
      {read.isError && <p role="alert" className="text-destructive">The code could not be loaded: {read.error.message}.</p>}
      <Button type="button" variant="outline" className="justify-self-start" busy={read.isPending && "Loading…"} onClick={show}>{read.data ? "Show code again" : "Show current code"}</Button>
      <p className="text-xs text-muted-foreground">Compare it with the code in your authenticator app. Showing the code does not use it up. Each view is recorded.</p>
    </>
  );
}
