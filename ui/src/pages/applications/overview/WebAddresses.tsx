import { useApplicationAddresses, type Routing } from "@/api/applications/addresses";
import { Button } from "@/components/ui/button";
import { Status } from "@/components/ui/status";
import { IN_LINE } from "@/components/ui/in-text";
import { Fact, When } from "@/components/ui/values";

import type { AppPage } from "../page/asks";

const SAID = { pending: "Waiting", ready: "Works", failed: "Failed" } as const;

/** Whether visitors are led here, which an automation of the administrators sets up. */
function Leads({ routing, go }: { routing: Routing; go: AppPage["go"] }) {
  const { message, checked_at: at, pending_since: since, run_id: run, run_script_id: script } = routing;
  return (
    <div className="text-xs">
      <Status word={SAID[routing.status]} tone={routing.overdue ? "bad" : undefined} />
      {message && routing.status !== "ready" && <p className="text-muted-foreground wrap-anywhere">{message}</p>}
      {since && <p className="text-muted-foreground">Waiting since <When at={since} className={IN_LINE} /></p>}
      {at && <p className="text-muted-foreground">Checked <When at={at} className={IN_LINE} /></p>}
      {run && script && <Button type="button" variant="link" size="xs" className="-ml-1 px-1" onClick={() => go(`/automations/${script}/runs/${run}`)}>Open the run</Button>}
    </div>
  );
}

/** Every address that leads to the application itself, not to one of its environments. */
export function WebAddresses({ detail, go }: AppPage) {
  const { data } = useApplicationAddresses(detail.application.name);
  const all = [data?.page_origin ?? "", ...(data?.domains ?? []).map((d) => `https://${d}`)].filter(Boolean);
  if (all.length === 0) return null;
  return (
    <Fact label="Web addresses">
      {all.map((address) => <div key={address}><a href={address} target="_blank" rel="noreferrer" className="inline-flex items-center rounded-sm text-link wrap-anywhere max-md:min-h-11 hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring">{address.replace("https://", "")}</a></div>)}
      {data?.page_origin_routing && <Leads routing={data.page_origin_routing} go={go} />}
    </Fact>
  );
}
