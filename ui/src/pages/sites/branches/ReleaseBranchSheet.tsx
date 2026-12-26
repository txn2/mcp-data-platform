import { useState } from "react";
import { Package } from "lucide-react";

import { useSiteRefresh } from "@/api/sites/base";
import { useReleaseBranch, type BranchCheck, type BranchReleased } from "@/api/sites/branches";
import { findReleases } from "@/api/sites/releases";
import type { Site } from "@/api/sites/site";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import type { PickSource } from "@/lib/picker";
import { sayCount, sayWhen } from "@/lib/values";
import { FormSheet } from "../FormSheet";
import { NOTE_MAX, quoted } from "../words";
import { isMissing, isOpen, stillOpen } from "./openItems";
import { Waiting } from "./Waiting";

const releaseSource = (branch: string, now: number): PickSource => ({
  word: ["release", "releases"],
  placeholder: "Search by number or note",
  search: async (text) => {
    const { items, total } = await findReleases(branch, text);
    return { total, items: items.map((r) => ({ id: String(r.number), name: `Release ${sayCount(r.number)}`, detail: `${r.number === now ? "In dev now. " : ""}${r.note.trim().slice(0, 90) || "No note"}, ${sayWhen(new Date(r.created_at))}`, group: "Releases of this branch", icon: Package })) };
  },
});

/** Puts a release of the branch into dev of the site it came from. */
export function ReleaseBranchSheet({ site, check, kept, onClose, onReleased }: { site: Site; check: BranchCheck; kept: string[]; onClose: () => void; onReleased: (r: BranchReleased) => void }) {
  const now = String(check.branch_release);
  const [release, setRelease] = useState<string | null>(now);
  const [note, setNote] = useState("");
  const send = useReleaseBranch(site.name);
  const [original, branch] = [useSiteRefresh(check.original), useSiteRefresh(site.name)];
  const go = () => send.mutate({ release: Number(release), note: note.trim() }, {
    onSuccess: (r) => {
      original();
      branch();
      onReleased(r);
    },
  });
  const left = stillOpen(check, kept);
  return (
    <FormSheet title={`Release into ${check.original}`} about={quoted(site.name)} act="Release" acting="Releasing…" fault="The branch could not be released" dirty={Boolean(note) || release !== now} busy={send.isPending} error={send.error} onSubmit={go} onClose={onClose}>
      <p>The files are published as a new release in dev of {check.original}. Visitors see the current site until you promote the release. The branch can no longer be changed afterwards.</p>
      {left && (
        <Note tone="warn" title={`Unresolved: ${left}.`}>
          <p>{check.changes.some((c) => isOpen(c, kept)) && `Changes in ${check.original} will be lost if you do not copy them.  `}{check.missing_pages.some(isMissing) && "Old links to missing pages show “Not found”."}</p>
        </Note>
      )}
      <Waiting check={check} />
      <PickOneField label="Release of this branch" required missing="Select a release." value={release} known={[{ id: now, name: `Release ${sayCount(check.branch_release)}`, detail: "In dev now", icon: Package }]} onChange={setRelease} source={releaseSource(site.name, check.branch_release)} />
      <TextAreaField label="Note" help="Describe the changes. The note is shown next to the release." max={NOTE_MAX} value={note} onChange={setNote} />
    </FormSheet>
  );
}
