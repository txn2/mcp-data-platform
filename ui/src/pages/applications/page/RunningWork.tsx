import { useJob, useNewestJob, type Job } from "@/api/applications/jobs";
import { useName } from "@/api/portal/hooks/names";
import { Note } from "@/components/ui/say";
import { IN_LINE } from "@/components/ui/in-text";
import { When } from "@/components/ui/values";
import type { AppPage } from "./asks";

const DOES: Record<Job["kind"], (environment?: string) => string> = {
  import: () => "It is being imported",
  release: (to) => `A release to ${to} is running`,
  promote: (to) => `A promotion to ${to} is running`,
  rollback: (to) => `${to} is being rolled back`,
  prepare: () => "Its automations and migrations are being prepared for more environments",
};
const AT: Record<Job["step"], string> = {
  checking: "Checking", creating: "Creating the application", parts: "Creating the automations", migrations: "Applying the migrations", switching: "Switching to the other versions",
  releasing: "Making the release", testing: "Testing the changes", saving: "Saving the new versions",
};

/** Work that somebody started and that still runs, also when the page was opened after it began. */
export function RunningWork({ id, mayEdit }: AppPage) {
  const newest = useNewestJob(id, mayEdit).data;
  const { job = newest } = useJob(newest?.status === "running" ? newest.id : null);
  const by = useName(job?.started_by);
  if (job?.status !== "running") return null;
  return (
    <Note title={`${DOES[job.kind](job.environment)}.`}>
      {AT[job.step]}{job.of ? `, ${job.done ?? 0} of ${job.of}` : ""}. Started <When at={job.started_at} className={IN_LINE} /> by {by ?? job.started_by}. You can leave this page. The work continues.
    </Note>
  );
}
