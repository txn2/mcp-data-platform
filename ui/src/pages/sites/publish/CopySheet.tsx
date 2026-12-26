import { useState } from "react";

import { makesRelease, useRunningJobs, type SiteJob } from "@/api/sites/jobs";
import { useCopyWebsite } from "@/api/sites/publish";
import { DEV, environmentOf, type Site } from "@/api/sites/site";
import { useSiteLimits } from "@/api/sites/siteList";
import { TextField } from "@/components/ui/text-field";
import { formatBytes } from "@/lib/format";
import { plural, sayCount } from "@/lib/values";
import { FormSheet } from "../FormSheet";
import type { DialogProps } from "../frame/dialogs";
import { bareAddress as bare, NOTE_MAX, quoted } from "../words";
import { CopyResult } from "./CopyResult";
import { JobWindow } from "./JobWindow";
import { OpenDev } from "./PublishSheet";
import { useSendings } from "./sending";
import { useFollow } from "./useFollow";

/** Bringing a website that exists somewhere else into dev (#3379). */
export function CopySheet({ site, asked, onClose, onNavigate }: DialogProps) {
  const followed = useSendings((s) => s.jobs[site.name]);
  const running = useRunningJobs(site.name, true).data?.jobs.find(makesRelease);
  const [again, setAgain] = useState<SiteJob | null>(null);
  useFollow(site.name, followed, onNavigate);
  const id = followed ?? asked.job ?? running?.id;
  const set = useSendings((s) => s.follow);
  if (id && (!again || followed)) {
    return <JobWindow site={site} id={id} copy onClose={onClose} onAgain={(job) => { set(site.name, undefined); setAgain(job); }} done={(job) => ({
      result: { title: `${bare(job.source)} is copied`, text: `Release ${sayCount(job.release)} in dev has ${plural(job.pages, "page")}, ${formatBytes(job.bytes)}.` },
      actions: <OpenDev site={site} />,
      more: <CopyResult site={site} job={job} />,
    })} />;
  }
  return <CopyForm site={site} address={again?.source} onClose={onClose} onStarted={(job) => set(site.name, job)} />;
}

const LONGEST = 2048;
const complete = (address: string) => (/^[a-z][a-z0-9+.-]*:/i.test(address) ? address : `https://${address}`);

export function addressProblem(typed: string): string {
  const address = typed.trim();
  if (address.length > LONGEST) return "This address is too long. It can have up to 2,048 characters.";
  return /^https?:\/\/[^/\s.]+(\.[^/\s.]+)+(\/\S*)?$/i.test(complete(address)) ? "" : "This is not a complete web address.";
}

function CopyForm({ site, address: before = "", onClose, onStarted }: { site: Site; address?: string; onClose: () => void; onStarted: (job: string) => void }) {
  const [address, setAddress] = useState(before);
  const [note, setNote] = useState("");
  const copy = useCopyWebsite(site.name);
  const limits = useSiteLimits().data?.limits;
  const release = environmentOf(site, DEV)?.release ?? 0;
  return (
    <FormSheet title="Copy a website into dev" about={quoted(site.name)} act="Start copying" acting="Starting…" fault="Copying was not started" dirty={address !== before || note !== ""} busy={copy.isPending} error={copy.error} onSubmit={() => copy.mutate({ url: complete(address.trim()), note: note.trim() }, { onSuccess: (job) => onStarted(job.id) })} onClose={onClose}>
      <p>The pages, pictures and files of the website are copied into release {sayCount(release + 1)} in dev. The website itself does not change.</p>
      <TextField label="Address of the website" required missing="Type the address of the website." example="https://www.example.org" check={addressProblem} value={address} onChange={setAddress} help={`Copying starts at this page and follows its links on the same website.${limits ? ` Up to ${plural(limits.crawl_max_pages, "page")} and ${formatBytes(limits.crawl_max_bytes)}.` : ""}`} />
      <TextField label="Note for the release" max={NOTE_MAX} help="If you leave this empty, the note names the copied website." value={note} onChange={setNote} />
    </FormSheet>
  );
}
