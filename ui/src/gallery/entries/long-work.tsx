import { useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { JobPanel, JobRow, ProgressBar, type JobPanelProps, type JobProblem, type StopQuestion } from "@/components/ui/job";
import { Sheet } from "@/components/ui/sheet";
import { followJob } from "@/lib/jobFollow";
import type { JobState } from "@/lib/job";
import { toast } from "@/lib/toast";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

const wait = (ms = 700) => new Promise<void>((done) => setTimeout(done, ms));
const ago = (seconds: number) => new Date(Date.now() - seconds * 1000);

const STEPS = [{ name: "Reading the files" }, { name: "Writing the files", total: 1204, unit: "file" }, { name: "Drawing the pages", total: 46, unit: "page" }, { name: "Switching visitors to version 15" }];
const STOP: StopQuestion = { title: "Stop releasing?", text: "Visitors keep seeing version 14. The unfinished files are deleted.", act: "Stop releasing", run: () => wait() };
const REFUSES: StopQuestion = { ...STOP, run: async () => { await wait(); throw new Error("dropped"); } };
const RELEASE = {
  name: "Releasing version 15 to staging",
  steps: STEPS,
  usual: "Usually 2 to 3 minutes.",
  usualMost: 180,
  leave: "You can leave this page. The release continues, and version 15 appears under Releases.",
};
const LOG = "16:08:55  Reading the files\n16:08:57  1,204 files, 48 MB\n16:08:57  Writing the files\n16:09:41  Drawing the pages\n16:10:02  opening-hours.html: img/harbor.png not found\n16:10:02  Stopped";
const PROBLEMS: JobProblem[] = Array.from({ length: 46 }, (_, i) => ({ what: `stores/store-${String(i + 1).padStart(3, "0")}.html`, why: "A link leads nowhere: /map" }));
const DONE = { title: "Version 15 is on staging" };

function Panel(props: JobPanelProps) {
  return <JobPanel className="w-full" {...props} />;
}

const nothing = () => {};

/** One that really runs, faster than a real one, so stopping it and its end can be tried. */
function Live() {
  const [state, setState] = useState<JobState | "ready">("ready");
  const [at, setAt] = useState(0);
  const [done, setDone] = useState(0);
  const [began, setBegan] = useState(() => new Date());
  useEffect(() => {
    if (state !== "running") return;
    const step = STEPS[at]!;
    const tick = setTimeout(() => {
      if (done + 1 < (step.total ? 5 : 2)) return setDone(done + 1);
      setDone(0);
      if (at === STEPS.length - 1) setState("done");
      else setAt(at + 1);
    }, 250);
    return () => clearTimeout(tick);
  }, [state, at, done]);
  const start = () => {
    setAt(0);
    setDone(0);
    setBegan(new Date());
    setState("running");
  };
  if (state === "ready") return <Button onClick={start}>Release to staging</Button>;
  const last = at === STEPS.length - 1;
  return (
    <Panel
      {...RELEASE}
      id="release-15"
      state={state}
      at={at}
      done={((STEPS[at]!.total ?? 0) * done) / 5}
      startedAt={began}
      tookMs={9_000}
      stop={{ ...STOP, run: async () => { await wait(300); setState("stopped"); } }}
      noStop={last ? "It can no longer be stopped: visitors are being switched right now." : undefined}
      result={state === "stopped" ? { title: "You stopped it", text: "Visitors still see version 14. Nothing of version 15 was kept." } : DONE}
      actions={state === "done" && <Button onClick={nothing}>Open staging</Button>}
      onAgain={state === "stopped" ? start : undefined}
      onClose={() => setState("ready")}
    />
  );
}

function Messages() {
  const [open, setOpen] = useState(false);
  const [back, setBack] = useState(false);
  return (
    <>
      <Button variant="outline" onClick={() => toast({ text: "Saved" })}>Say it</Button>
      <Button variant="outline" onClick={() => { setBack(false); toast({ text: `“${LONG_NAME}” moved to Trash`, undo: () => setBack(true) }); }}>Delete, with Undo</Button>
      <Button variant="outline" onClick={() => followJob({ id: "elsewhere", every: 400, check: async () => ({ text: "Version 15 is on staging", openLabel: "Open staging", open: () => setBack(true) }) })}>Leave a release running</Button>
      <Button variant="outline" onClick={() => setOpen(true)}>With a sheet open</Button>
      <span role="status">{back ? "It was pressed" : ""}</span>
      <Sheet open={open} onClose={() => setOpen(false)} title="Edit details" dirty={false} footer={<Button onClick={() => toast({ text: "Link copied" })}>Copy link</Button>}>
        <p>The message is shown above the buttons, since the page behind is out of use.</p>
      </Sheet>
    </>
  );
}

const rows = (
  <div className="w-full">
    <JobRow name="Releasing version 15 of “Store finder”" state="running" why="Writing the files, 804 of 1,204" share={67} startedAt={ago(72)} stop={STOP} />
    <JobRow name={`Importing “${LONG_NAME}”`} state="running" why="Loading its data" startedAt={ago(190)} stop={REFUSES} />
    <JobRow name="Capturing “Opening hours”" state="waiting" why="2 others go first" stop={STOP} />
    <JobRow name={`Releasing “${LONG_WORD}”`} state="failed" why="A picture is not there: img/logo.png" tookMs={65_000} onOpen={nothing} />
    <JobRow name="Indexing “Store manuals”" state="problems" why="2 of 140 files could not be loaded" tookMs={4_210_000} onOpen={nothing} />
    <JobRow name="Copying “Store finder”" state="done" tookMs={8_000} onOpen={nothing} />
    <JobRow name="Capturing “Contact”" state="stopped" why="by Alex Rivera" tookMs={12_000} onOpen={nothing} />
  </div>
);

export const longWork: GalleryEntry = {
  id: "long-work",
  title: "Long-running work",
  covers: ["job", "toast"],
  use: "For work of more than about 3 seconds, or with steps. One line in a list of several, or on a page the work will change. When it ends after the person left, the message at the bottom says so.",
  avoid: "Up to about 3 seconds the button itself says it. Never a window that has to stay open. The message is never the only place something is said that a person has to act on.",
  specimens: [
    { name: "One that runs", show: () => <Live /> },
    { name: "Waiting its turn", show: () => <Panel {...RELEASE} name="Releasing version 17 to staging" state="waiting" ahead={2} stop={STOP} /> },
    { name: "Running", show: () => <Panel {...RELEASE} name="Releasing version 18 to staging" state="running" at={1} done={806} startedAt={ago(72)} stop={STOP} /> },
    { name: "Longer than usual, not counted, and stopping is refused", show: () => <Panel {...RELEASE} steps={undefined} name={`Running ${LONG_NAME}`} state="running" now="Harbor Street: 204 sales" startedAt={ago(460)} stop={REFUSES} /> },
    { name: "Can no longer be stopped", show: () => <Panel {...RELEASE} name="Releasing version 19 to staging" state="running" at={3} startedAt={ago(148)} stop={STOP} noStop="It can no longer be stopped: visitors are being switched right now." /> },
    { name: "Not heard from", show: () => <Panel {...RELEASE} name="Releasing version 20 to staging" state="running" at={1} done={480} startedAt={ago(50)} lost stop={STOP} /> },
    { name: "Done", show: () => <Panel {...RELEASE} name="Releasing version 21 to staging" state="done" tookMs={142_000} result={DONE} actions={<><Button>Open staging</Button><Button variant="outline">Release it to live</Button></>} onClose={nothing} /> },
    { name: "Completed with problems", show: () => <Panel {...RELEASE} name="Releasing version 22 to staging" state="problems" tookMs={151_000} result={{ title: "Version 15 is on staging, with 46 problems", problems: PROBLEMS, log: LOG }} actions={<Button>Open staging</Button>} onClose={nothing} /> },
    { name: "Failed", show: () => <Panel {...RELEASE} name="Releasing version 23 to staging" state="failed" tookMs={67_000} result={{ title: "It failed at “Drawing the pages”", text: "“opening-hours.html” uses a picture that is not there: img/harbor.png.", todo: "Add the picture, or take it out of the page. Then release again.", still: "Visitors still see version 14.", log: LOG }} actions={<Button>Open page</Button>} onAgain={nothing} onClose={nothing} /> },
    { name: "Took too long", show: () => <Panel {...RELEASE} name="Releasing version 24 to staging" state="late" tookMs={1_800_000} result={{ title: "The sign-in has expired", text: "It did not finish within 30 minutes.", still: "Visitors still see version 14." }} onAgain={nothing} onClose={nothing} /> },
    { name: "Someone who can only look", show: () => <Panel {...RELEASE} name="Releasing version 25 to staging" state="stopped" tookMs={41_000} result={{ title: "Alex Rivera stopped it", text: "Visitors still see version 14. Nothing of version 15 was kept." }} /> },
    { name: "In a list", show: () => rows },
    { name: "Only a bar", show: () => <><ProgressBar share={0} label="Uploading" /><ProgressBar share={38} label="Uploading" /><ProgressBar share={100} label="Uploading" /><ProgressBar share={null} label="Unpacking" /></> },
    { name: "The message at the bottom", show: () => <Messages /> },
  ],
};
