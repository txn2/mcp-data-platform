import { useState, type ReactNode } from "react";
import { Package } from "lucide-react";

import { useReleases, type Mark, type Post, type Release } from "@/api/admin/hooks/platformFeedback";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { whyNot } from "@/lib/discussion";
import type { PickItem } from "@/lib/picker";
import { plural, sayDate } from "@/lib/values";
import { titleOf } from "./words";

interface Props {
  posts: Post[];
  onSave: (args: Mark["args"]) => Promise<void>;
  onClose: () => void;
}

const RELEASE_MAX = 100;
const REASON_MAX = 1000;

const aboutOf = (posts: Post[]) => (posts.length === 1 ? <span className="line-clamp-2 wrap-anywhere">{titleOf(posts[0]!)}</span> : plural(posts.length, "post"));

/** Saving keeps the sheet open until it worked, with what was typed. */
function useSaving(onSave: Props["onSave"]) {
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState("");
  const save = async (args: Mark["args"]) => {
    setBusy(true);
    setFailed("");
    try {
      await onSave(args);
    } catch (e) {
      setBusy(false);
      setFailed(whyNot(e));
    }
  };
  return { busy, save, failure: failed ? <Note tone="error" title="The change could not be saved">{failed}</Note> : undefined };
}

function Ask({ title, go, posts, dirty, saving, onSubmit, onClose, children }: { title: string; go: string; posts: Post[]; dirty: boolean; saving: ReturnType<typeof useSaving>; onSubmit: () => void; onClose: () => void; children: ReactNode }) {
  return (
    <Sheet
      open
      kind="small"
      title={title}
      about={aboutOf(posts)}
      dirty={dirty}
      busy={saving.busy}
      failure={saving.failure}
      onSubmit={onSubmit}
      onClose={onClose}
      footer={<><Button type="button" variant="outline" disabled={saving.busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={saving.busy && "Saving…"}>{go}</Button></>}
    >
      {children}
    </Sheet>
  );
}

const itemOf = ({ version, current, since }: Release): PickItem => ({
  id: version, name: version, icon: Package,
  detail: current ? "Current version of this portal" : since && `Installed here on ${sayDate(new Date(since))}`,
});

function typed(text: string): PickItem | null {
  const version = text.trim();
  return version && [...version].length <= RELEASE_MAX ? { id: version, name: version, icon: Package, detail: "Not in the list of known releases" } : null;
}

/** Asks which release has what the posts asked for. */
export function ShipSheet({ posts, onSave, onClose }: Props) {
  const was = (posts.length === 1 && posts[0]!.status_release) || null;
  const [release, setRelease] = useState<string | null>(was);
  const saving = useSaving(onSave);
  const { data, isError, refetch } = useReleases();
  return (
    <Ask title={posts.length === 1 ? "Mark as shipped" : `Mark ${posts.length} posts as shipped`} go="Mark as shipped" posts={posts} dirty={release !== was} saving={saving} onSubmit={() => void saving.save({ release: release ?? "" })} onClose={onClose}>
      <PickOneField
        label="Release"
        required
        missing="Choose a release, or enter one."
        help="The release that contains the change. Agents that report the same problem again are informed about this release, and their reports are not counted. If the change does not solve the problem, mark the post as open again."
        value={release}
        onChange={setRelease}
        known={release ? [{ id: release, name: release, icon: Package }] : []}
        source={{
          word: ["release", "releases"],
          placeholder: "Search releases, or enter one",
          items: data?.map(itemOf),
          loading: !data && !isError,
          failed: isError && !data,
          onRetry: () => void refetch(),
          create: { label: "Use this release", make: typed },
          hint: `A release can have up to ${RELEASE_MAX} characters.`,
        }}
      />
    </Ask>
  );
}

/** Asks why nothing is done about the posts. Agents are told it. */
export function DeclineSheet({ posts, onSave, onClose }: Props) {
  const was = (posts.length === 1 && posts[0]!.status_reason) || "";
  const [reason, setReason] = useState(was);
  const saving = useSaving(onSave);
  return (
    <Ask title={posts.length === 1 ? "Decline post" : `Decline ${posts.length} posts`} go="Decline" posts={posts} dirty={reason !== was} saving={saving} onSubmit={() => void saving.save({ reason: reason.trim() })} onClose={onClose}>
      <TextAreaField
        label="Reason"
        required
        missing="Enter a reason."
        help="Agents that report the same problem again receive this text, and their reports are not counted. Explain what they can do instead."
        max={REASON_MAX}
        value={reason}
        onChange={setReason}
      />
    </Ask>
  );
}
