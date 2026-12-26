import { useState } from "react";
import { ExternalLink } from "lucide-react";

import { useRunningJobs, makesRelease } from "@/api/sites/jobs";
import { DEV, environmentAfter, type Site } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { externalLinkProps } from "@/lib/assetLinks";
import { sayCount } from "@/lib/values";
import { useSiteDialog, type DialogProps } from "../frame/dialogs";
import { JobWindow, SendingWindow, sayDone } from "./JobWindow";
import { PublishForm } from "./PublishForm";
import { send, useSendings } from "./sending";
import { useFollow } from "./useFollow";

/** Files into a new release of dev, from choosing them to the result (#3383). */
export function PublishSheet({ site, asked, onClose, onNavigate }: DialogProps) {
  const ask = useSiteDialog();
  const sending = useSendings((s) => s.sendings[site.name]);
  const followed = useSendings((s) => s.jobs[site.name]);
  const running = useRunningJobs(site.name, true).data?.jobs.find(makesRelease);
  const [again, setAgain] = useState(false);
  useFollow(site.name, followed, onNavigate);
  const id = followed ?? asked.job ?? running?.id;
  const start = () => {
    useSendings.getState().follow(site.name, undefined);
    setAgain(true);
  };
  if (sending) return <SendingWindow site={site} sending={sending} onClose={onClose} onAgain={start} onRest={() => void send(site.name, sending.from, sending.note)} />;
  if (id && (!again || followed)) {
    return <JobWindow site={site} id={id} copy={false} onClose={onClose} onAgain={start} done={(job) => ({
      result: { title: `Release ${sayCount(job.release)} published to dev`, text: <>{sayDone(job)}. {nextWords(site)}</> },
      actions: <Made site={site} onPromote={(environment) => ask({ kind: "promote", environment, release: job.release })} />,
    })} />;
  }
  return <PublishForm site={site} onClose={onClose} onStarted={(job) => useSendings.getState().follow(site.name, job)} />;
}

function nextWords(site: Site): string {
  const after = environmentAfter(site, DEV);
  if (!after) return "Check the result in dev.";
  return `Check the result in dev. ${after.name} ${after.release ? `still has release ${sayCount(after.release)}` : "has no release yet"} until you promote this one.`;
}

/** What to do with a release that was made just now. */
function Made({ site, onPromote }: { site: Site; onPromote: (environment: string) => void }) {
  const after = environmentAfter(site, DEV);
  return (
    <>
      {after && <Button type="button" onClick={() => onPromote(after.name)}>Promote to {after.name}…</Button>}
      <OpenDev site={site} />
    </>
  );
}

export function OpenDev({ site }: { site: Site }) {
  const address = site.addresses[DEV];
  if (!address) return null;
  return <Button asChild variant="outline"><a href={address} {...externalLinkProps(address)}><ExternalLink aria-hidden />Open dev</a></Button>;
}
