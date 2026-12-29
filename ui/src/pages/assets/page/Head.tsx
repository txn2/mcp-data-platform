import type { ReactNode } from "react";
import { ChevronLeft, ChevronRight, Copy, Download, ExternalLink, Eye, FolderKanban, FolderPlus, Link, MessageSquare, Pencil, SearchCheck, Share2, ShieldOff, SquareDashed, Tag, Trash2 } from "lucide-react";

import { useNames } from "@/api/portal/hooks/names";
import { HeadLabel } from "@/components/reading/ReadingHead";
import type { DocAction } from "@/components/renderers/docActions";
import { whyNotEdited } from "@/components/renderers/registry";
import { FeedbackButton } from "@/components/feedback/FeedbackButton";
import { SharedPageLink } from "@/components/share/SharedPageLink";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Badge } from "@/components/ui/badge";
import { Button, IconButton } from "@/components/ui/button";
import type { Neighbors } from "@/components/ui/list-sheet";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { useIsMobile } from "@/hooks/useIsMobile";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { plural, sayCount } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { statusWord } from "../parts/words";
import { editText } from "./Content";
import type { AssetThing } from "./thing";

export type AssetDoingHere = "about" | "status" | "verify" | "unverify" | "readers" | "keep" | "copy" | "share" | "collection" | "project" | "trash";

const by = (asset: AssetThing) => asset.versions?.find((v) => v.version === asset.asset.current_version)?.created_by;

/** What the asset is, how it stands and who has it, in one line. */
export function Line({ thing, from }: { thing: AssetThing; from?: ReactNode }) {
  const { asset, kind, can } = thing;
  const me = useAuthStore((s) => s.user?.email);
  const changer = by(thing);
  const names = useNames([asset.owner_email, ...(changer ? [changer] : [])]);
  const named = (email: string) => names[email.toLowerCase()] ?? email;
  const byWhom = changer && (changer === me ? " by you" : ` by ${named(changer)}`);
  return (
    <>
      <Standing asset={asset} />
      <span>{kind}</span>
      {can && <span>Version {asset.current_version}</span>}
      <span>Changed <When at={asset.updated_at} />{byWhom}</span>
      <span>{sayWhose(thing, named(asset.owner_email))}</span>
      {from}
    </>
  );
}

function Standing({ asset: { status, verification: check } }: Pick<AssetThing, "asset">) {
  const word = statusWord(status?.value);
  return (
    <>
      {word && <Status word={word} />}
      {check && status?.value !== "deprecated" && (check.changed_since_verified ? <Badge variant="warning">Changed since verified</Badge> : <Badge>Verified</Badge>)}
    </>
  );
}

function sayWhose({ mine, admin, can, who }: AssetThing, owner: string): string {
  if (mine) return sayShared(who);
  if (admin) return `Owner: ${owner || "none"}`;
  return `${owner} shared this asset with you${can ? ". You can edit it" : ""}`;
}

function sayShared(who: AssetThing["who"]): string {
  if (!who) return "";
  if (who.link) return "Anyone with the public link can open it";
  if (who.everyone) return "Everyone signed in can open it";
  const people = who.people.filter((p) => !p.owner).length;
  const n = people + who.personas.length;
  if (n === 0) return "Only you can open it";
  if (who.personas.length === 0) return `Shared with ${plural(people, "person", "people")}`;
  return people === 0 ? `Shared with ${plural(n, "persona")}` : `Shared with ${sayCount(n)} people and personas`;
}

/** The assets before and after this one in the collection it was opened from. */
export function CollectionSteps({ name, steps }: { name: string; steps: Neighbors }) {
  const phone = useIsMobile();
  return (
    <span className="flex items-center gap-0.5">
      <IconButton label="Previous asset in the collection" reason={steps.at === 0 && "First asset"} onClick={() => steps.onStep(-1)}><ChevronLeft aria-hidden /></IconButton>
      <span role="status">{sayCount(steps.at + 1)} of {sayCount(steps.total)}{!phone && <> in “<bdi>{name}</bdi>”</>}</span>
      <IconButton label="Next asset in the collection" reason={steps.at === steps.total - 1 && "Last asset"} onClick={() => steps.onStep(1)}><ChevronRight aria-hidden /></IconButton>
    </span>
  );
}

interface ActionsProps {
  thing: AssetThing;
  /** The earlier version that is shown. */
  old?: number;
  busy: boolean;
  onDownload: () => void;
  onDo: (what: AssetDoingHere) => void;
}

/** What people do most with an asset. A viewer keeps a copy; only its owner shares it. */
export function Actions({ thing, old, busy, onDownload, onDo }: ActionsProps) {
  const { asset, admin, boss, can, mine } = thing;
  const { download, assets } = usePortalAccess();
  const sharing = useAuthStore((s) => s.canShare());
  const phone = useIsMobile();
  return (
    <>
      <SharedPageLink />
      {boss && sharing && <Button type="button" variant="outline" onClick={() => onDo("share")}><Share2 aria-hidden /><HeadLabel>Share</HeadLabel></Button>}
      {!mine && !admin && assets === "own" && <Button type="button" variant="outline" onClick={() => onDo("copy")}><Copy aria-hidden /><HeadLabel>Save a copy</HeadLabel></Button>}
      {download && <Button type="button" variant="outline" busy={busy && "Preparing…"} onClick={onDownload}><Download aria-hidden /><HeadLabel>{old ? `Download version ${old}` : "Download"}</HeadLabel></Button>}
      {!phone && <FeedbackButton target={{ type: "asset", id: asset.id, version: asset.current_version }} canModerate={can} />}
    </>
  );
}

interface MenuProps {
  thing: AssetThing;
  /** "HTML" or "text", where its text can be changed here. */
  text?: string;
  onText: () => void;
  /** Its public page, where it has one. */
  publicPage?: string;
  docActions: DocAction[];
  onDo: (what: AssetDoingHere) => void;
}

const line = (id: string, label: string, icon: Action["icon"], onSelect: () => void, reason?: string): Action => ({ id, label, icon, onSelect, reason });

/** Everything else, in the order of how often it is needed. */
export function Menu(props: MenuProps) {
  const { thing } = props;
  const phone = useIsMobile();
  if (!phone) return <Drawn {...props} />;
  return (
    <FeedbackButton target={{ type: "asset", id: thing.id, version: thing.asset.current_version }} canModerate={thing.can}>
      {(open) => <Drawn {...props} onFeedback={open} />}
    </FeedbackButton>
  );
}

function changes({ thing, text, onText, onDo }: MenuProps): Action[] {
  const { can, mayVerify, mayUnverify, released, asset } = thing;
  return [
    ...(can ? [line("about", "Edit name, description, tags…", Pencil, () => onDo("about"))] : []),
    ...(can && text ? [line("text", editText(text), Pencil, onText, whyNotEdited(asset.size_bytes))] : []),
    ...(can ? [line("status", "Set status…", Tag, () => onDo("status"))] : []),
    ...(mayVerify ? [line("verify", asset.verification ? "Verify again…" : "Verify…", SearchCheck, () => onDo("verify"))] : []),
    ...(mayUnverify ? [line("unverify", "Remove verification", ShieldOff, () => onDo("unverify"))] : []),
    ...(can ? [line("readers", "Version shown to readers…", Eye, () => onDo("readers"), released ? "The version is set by the application’s release." : undefined)] : []),
  ];
}

function Drawn({ onFeedback, ...props }: MenuProps & { onFeedback?: () => void }) {
  const { thing, publicPage, docActions, onDo } = props;
  const { assets } = usePortalAccess();
  const { admin, boss, mine, base, id } = thing;
  const organize = [
    ...(admin ? [] : [line("collection", "Add to collection…", FolderPlus, () => onDo("collection")), line("project", "Add to project…", FolderKanban, () => onDo("project"))]),
    ...(mine && assets === "own" ? [line("copy", "Save a copy…", Copy, () => onDo("copy"))] : []),
    line("link", "Copy link", Link, () => copyLink(inBase(`${base}/${encodeURIComponent(id)}`))),
    ...(publicPage ? [line("public", "Open public page", ExternalLink, () => window.open(publicPage, "_blank", "noopener"))] : []),
  ];
  const document = docActions.map((a) => line(a.id, a.label, a.icon ?? SquareDashed, a.onSelect, a.disabled ? "The file is being prepared." : undefined));
  return (
    <ActionMenu
      label="More actions"
      groups={[onFeedback ? [line("feedback", "Feedback", MessageSquare, onFeedback)] : [], document, changes(props), organize].filter((g) => g.length > 0)}
      destructive={boss ? [{ id: "trash", label: "Move to Trash…", icon: Trash2, onSelect: () => onDo("trash") }] : []}
    />
  );
}
