import type { ReactNode } from "react";
import { ChevronRight, Hash, Link, Mail, Webhook } from "lucide-react";

import { useSetEditorsShare, type PortalChannel } from "@/api/portal/hooks";
import type { Share } from "@/api/portal/types";
import { AccessLine } from "@/components/ui/access-row";
import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { KindPicture } from "@/components/ui/values";
import { toast } from "@/lib/toast";
import { plural, sayWhen } from "@/lib/values";
import { cn } from "@/lib/utils";
import { sayDay } from "@/lib/accessDay";
import { postedWhere } from "./postedWhere";
import { generalMode, MODES, opened } from "./model";

interface Props {
  assetId: string;
  /** Whether the owner lets editors share, where the item has that setting (#2940). */
  editorsShare: boolean | undefined;
  posts: Share[];
  /** Links made before an item had one general link. */
  otherLinks: Share[];
  channels: PortalChannel[];
  open: boolean;
  onOpen: (open: boolean) => void;
  /** Asks before the link stops: it cannot be brought back. */
  onStop: (link: Share, where?: string) => void;
}

function summary({ editorsShare, posts, otherLinks }: Props): string {
  const parts = [
    posts.length > 0 && plural(posts.length, "channel post"),
    otherLinks.length > 0 && plural(otherLinks.length, "older link"),
    editorsShare !== undefined && (editorsShare ? "editors can add people" : "only you can add people"),
  ].filter(Boolean).join(", ");
  return parts.charAt(0).toUpperCase() + parts.slice(1);
}

/** MoreSettings holds what few visits need, with a line that says what is in it. */
export function MoreSettings(props: Props) {
  const { open, onOpen, posts, otherLinks } = props;
  const inside = summary(props);
  if (!inside) return null;
  return (
    <div className="grid min-w-0 gap-4">
      <Button type="button" variant="ghost" wrap data-more aria-expanded={open} className="-mx-1.5 items-start justify-start gap-2 px-1.5 font-normal" onClick={() => onOpen(!open)}>
        <ChevronRight aria-hidden className={cn("mt-0.5 size-4 shrink-0 motion-safe:transition-transform", open && "rotate-90")} />
        <span className="min-w-0"><span className="block font-semibold">More sharing settings</span><span className="block text-xs text-muted-foreground">{inside}</span></span>
      </Button>
      {open && props.editorsShare !== undefined && <EditorsShare assetId={props.assetId} on={props.editorsShare} />}
      {open && posts.length > 0 && <Links title="Posted to channels">{posts.map((p) => <PostRow key={p.id} post={p} channels={props.channels} onStop={props.onStop} />)}</Links>}
      {open && otherLinks.length > 0 && <Links title="Older links that still work">{otherLinks.map((l) => <OtherRow key={l.id} link={l} onStop={props.onStop} />)}</Links>}
    </div>
  );
}

function EditorsShare({ assetId, on }: { assetId: string; on: boolean }) {
  const set = useSetEditorsShare(assetId);
  const change = (next: boolean) => set.mutate(next, { onSuccess: () => toast({ text: next ? "Editors can add people" : "Only you can add people" }) });
  return (
    <div className="grid min-w-0 gap-2">
      <CheckField label="Editors can add people" help="Anyone who can edit this can share it with others. The people they add can only view." value={on} onChange={(next) => { if (!set.isPending) change(next); }} />
      {set.error && <Note tone="error" title="It was not saved.">{set.error.message}</Note>}
    </div>
  );
}

function Links({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="grid min-w-0 gap-1">
      <h4 className="font-semibold">{title}</h4>
      <ul className="grid min-w-0 divide-y">{children}</ul>
    </section>
  );
}

const SIGNS: Record<string, typeof Hash> = { Email: Mail, Webhook };

function PostRow({ post, channels, onStop }: { post: Share; channels: PortalChannel[]; onStop: Props["onStop"] }) {
  const where = postedWhere(post.posted_to ?? "", channels);
  const name = where.channel || "a channel";
  const open = generalMode(post) === "public" ? `Anyone can open it${post.expires_at ? ` until ${sayDay(post.expires_at)}` : ""}` : "People sign in to open it";
  return (
    <li data-testid="posted-row">
      <AccessLine
        picture={<KindPicture icon={SIGNS[where.kind] ?? Hash} size="large" />}
        name={where.channel || "A channel"}
        detail={<>{[where.kind, `posted ${sayWhen(new Date(post.created_at))}`, opened(post.access_count)].filter(Boolean).join(" · ")}<br />{open}</>}
      >
        <Button type="button" variant="ghost" aria-label={`Stop link… in ${name}`} onClick={() => onStop(post, name)}>Stop link…</Button>
      </AccessLine>
    </li>
  );
}

function OtherRow({ link, onStop }: { link: Share; onStop: Props["onStop"] }) {
  const times = opened(link.access_count);
  return (
    <li data-testid="other-link">
      <AccessLine picture={<KindPicture icon={Link} size="large" />} name={MODES[generalMode(link)].label} detail={times.charAt(0).toUpperCase() + times.slice(1)}>
        <Button type="button" variant="ghost" aria-label={`Stop link… made ${sayWhen(new Date(link.created_at))}`} onClick={() => onStop(link)}>Stop link…</Button>
      </AccessLine>
    </li>
  );
}
