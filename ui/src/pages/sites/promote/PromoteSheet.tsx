import { useState, type ReactNode } from "react";
import { ArrowRight } from "lucide-react";

import { useSiteDone } from "@/api/sites/base";
import { usePromote, waits } from "@/api/sites/environments";
import { environmentBefore, environmentOf, pictureOf, statusOf, type Site, type SiteEnvironment, type SiteFacts } from "@/api/sites/site";
import { Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import { sayCount } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { openTo } from "../environments/openTo";
import { FormSheet } from "../FormSheet";
import type { DialogProps } from "../frame/dialogs";
import { ChangedFiles } from "../releases/ChangedFiles";
import { SitePicture } from "./SitePicture";

/** Who will see it. The first thing to know before a release is moved. */
export function WhoSees({ environment: e, facts }: { environment: SiteEnvironment; facts?: SiteFacts }) {
  const { words } = openTo(e, facts?.environments.find((f) => f.name === e.name), facts?.internal_people);
  if (e.public_domains.length > 0) return <><b>Anyone can open {e.name}</b> at {e.public_domains[0]}{e.public_domains.length > 1 && ` and ${e.public_domains.length - 1} more`}.</>;
  return words.startsWith("Only") ? <>Only people it is shared with can open {e.name}.</> : <><b>{words}</b> can open {e.name}.</>;
}

function When({ environment: e, asks }: { environment: SiteEnvironment; asks: boolean }) {
  if (statusOf(e) === "offline") return <>{e.name} is offline and stays offline until you bring it online.</>;
  if (statusOf(e) === "redirect") return <>It redirects visitors, so they do not see the release yet.</>;
  return asks ? <>They will see the new release after it is approved and promoted.</> : <>They will see the new release immediately.</>;
}

/** What visitors see now, and what they will see. */
export function BeforeAfter({ now, next }: { now: { src?: string; words: ReactNode }; next: { src?: string; words: ReactNode } }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-2">
      <figure className="grid gap-1"><SitePicture src={now.src} alt="Current home page" /><figcaption className="text-muted-foreground">{now.words}</figcaption></figure>
      <ArrowRight aria-hidden className="size-4 text-muted-foreground" />
      <figure className="grid gap-1"><SitePicture src={next.src} alt="New home page" /><figcaption className="font-medium">{next.words}</figcaption></figure>
    </div>
  );
}

/** Puts the release of one environment into the next (#3384). */
export function PromoteSheet({ site, facts, asked, onClose }: DialogProps) {
  const e = environmentOf(site, asked.environment ?? "");
  const before = environmentBefore(site, asked.environment ?? "");
  return e && before ? <Promote site={site} facts={facts} e={e} before={before} made={asked.release} onClose={onClose} /> : null;
}

const ASK = { act: "Request approval", acting: "Sending the request…", fault: "The approval could not be requested" };

function Approval({ environment: e, asks }: { environment: SiteEnvironment; asks: boolean }) {
  if (!asks) return <Note tone="info" title={`Releases to ${e.name} require approval from an administrator.`}>As an administrator, you approve the release when you promote it.</Note>;
  return <Note tone="info" title="Approval required">Until then, {e.name} {e.release ? `keeps release ${sayCount(e.release)}` : "stays empty"}.</Note>;
}

function Promote({ site, facts, e, before, made, onClose }: { site: Site; facts?: SiteFacts; e: SiteEnvironment; before: SiteEnvironment; made?: number; onClose: () => void }) {
  const [reason, setReason] = useState("");
  // The release that is shown is the one that is promoted, also when somebody publishes meanwhile.
  // One that was made just now is given: the site may not be read again yet.
  const [release] = useState(made ?? before.release);
  const admin = useAuthStore((s) => s.user?.is_admin ?? false);
  const asks = e.requires_approval === true && !admin;
  const words = asks ? ASK : { act: `Promote to ${e.name}`, acting: "Promoting…", fault: "The release could not be promoted" };
  const promote = usePromote(site.name);
  const done = useSiteDone(site.name);
  const send = () =>
    promote.mutate({ from: before.name, to: e.name, release, ...(asks && { reason: reason.trim() }) }, {
      onSuccess: (a) => {
        onClose();
        if (waits(a)) done("Approval requested");
        else done(statusOf(e) === "online" ? `${e.name} now has release ${sayCount(release)}` : `${e.name} now has release ${sayCount(release)}, but is not online`, a.undo);
      },
    });
  return (
    <FormSheet
      title={`Promote release ${sayCount(release)} to ${e.name}?`}
      about={e.release ? `${e.name} currently has release ${sayCount(e.release)}` : `${e.name} has no release yet`}
      {...words}
      dirty={reason !== ""}
      busy={promote.isPending}
      error={promote.error}
      onSubmit={send}
      onClose={onClose}
    >
      <p><WhoSees environment={e} facts={facts} /> <When environment={e} asks={asks} /></p>
      {e.promote_warning && <Note tone="warn" title="The application is behind">{e.promote_warning}</Note>}
      {e.requires_approval && <Approval environment={e} asks={asks} />}
      {e.release > 0
        ? <>
          <BeforeAfter now={{ src: pictureOf(site.name, e.name, e.release, e.tile_drawn_at), words: `Current: release ${sayCount(e.release)}` }} next={{ src: pictureOf(site.name, before.name, release, before.tile_drawn_at), words: `New: release ${sayCount(release)}` }} />
          <ChangedFiles site={site.name} from={e.release} to={release} none="No file changes." failed="You can still promote the release." />
        </>
        : <><p>This is the first release in {e.name}.</p><SitePicture src={pictureOf(site.name, before.name, release, before.tile_drawn_at)} alt="New home page" className="max-w-80" /></>}
      {asks && <TextAreaField label="Reason" max={2000} help="Shown to the administrator who reviews the request." value={reason} onChange={setReason} />}
    </FormSheet>
  );
}
