import { ExternalLink, Link, Share2, TriangleAlert, X } from "lucide-react";

import type { ListedItem } from "@/api/portal/hooks/projectItems";
import { Marked } from "@/components/patterns/Marked";
import { ActionMenu } from "@/components/ui/action-menu";
import { When } from "@/components/ui/values";
import { copyLink } from "@/lib/copyLink";
import { inApp, inBase } from "@/lib/inApp";
import { useAuthStore } from "@/stores/auth";
import { LinkTo, PersonName } from "../parts";
import { actions, type Navigate } from "../words";
import { changedAt, isFailing, KINDS, personOf, sayFacts, teamAccess } from "./things";

export interface RowProps {
  project: string;
  find: string;
  /** Items of sub-projects are listed too. */
  below?: boolean;
  onShare: (item: ListedItem) => void;
  onTakeOut: (item: ListedItem) => void;
  onNavigate: Navigate;
}

const SITE = {
  view: "Everyone on the team can view this site.",
  manage: "Everyone on the team can manage this site.",
  none: "The team does not have access to this site. Its public pages are available to everyone.",
};

/** One thing of the project: what it is, whose, and when it changed. */
export function ThingRow({ item: i, find, onNavigate, ...menu }: RowProps & { item: ListedItem }) {
  const { icon: Icon } = KINDS[i.kind];
  const path = i.path ? inApp(i.path) : "";
  const person = personOf(i);
  const at = changedAt(i);
  const name = <span className="line-clamp-3 wrap-anywhere"><Marked text={i.name || "No name"} find={find} /></span>;
  return (
    <li data-thing={`${i.kind}:${i.id}`} className="flex min-w-0 items-center gap-2.5 border-t py-1 first:border-t-0">
      <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />
      <div className="min-w-0 flex-1 py-0.5">
        {path ? <LinkTo to={path} data-focus={`thing-${i.kind}:${i.id}`} onNavigate={onNavigate} className="font-medium">{name}</LinkTo> : <span className="font-medium">{name}</span>}
        <p className="line-clamp-2 text-xs wrap-anywhere text-muted-foreground">
          <Facts item={i} find={find} />
          {at && <span className="before:mx-1 before:content-['·'] md:hidden"><When at={at} /></span>}
        </p>
      </div>
      <span className="w-34 shrink-0 truncate text-xs text-muted-foreground max-md:hidden">{person && <PersonName email={person} />}</span>
      <span className="w-26 shrink-0 text-right text-xs text-muted-foreground max-md:hidden">{at && <When at={at} />}</span>
      <RowMenu item={i} path={path} {...menu} />
    </li>
  );
}

function Facts({ item: i, find }: { item: ListedItem; find: string }) {
  const said = [
    isFailing(i) && <span key="bad" className="inline-flex items-center gap-1 text-destructive"><TriangleAlert aria-hidden className="size-3.25" />Failing</span>,
    sayFacts(i) && <Marked key="facts" text={sayFacts(i)} find={find} />,
    i.below && i.project_name && <span key="in">in {i.project_name}</span>,
  ].filter(Boolean);
  return said.map((s, n) => <span key={n}>{n > 0 && " · "}{s}</span>);
}

const SiteAccess = ({ level = "none" }: { level?: keyof typeof SITE }) => <span className="font-normal">{SITE[level]}</span>;

const toOpen = (path: string) => [
  { id: "tab", label: "Open in a new tab", icon: ExternalLink, onSelect: () => void window.open(inBase(path), "_blank", "noopener") },
  { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(window.location.origin + inBase(path)) },
];

/** Whether the reader may share a site with the team, or why not. */
function useSharing(i: ListedItem, project: string) {
  const admin = useAuthStore((s) => s.isAdmin());
  if (i.kind !== "site") return { shares: false };
  const access = teamAccess(i, project);
  const owns = admin || i.facts.owns === true;
  return { access, shares: !i.below && (owns || i.facts.manages === true), reason: access?.level === "manage" && !owns ? "Only the owner or an administrator can do this" : undefined };
}

function RowMenu({ item: i, path, project, onShare, onTakeOut }: Omit<RowProps, "find" | "onNavigate"> & { item: ListedItem; path: string }) {
  const { access, shares, reason } = useSharing(i, project);
  return (
    <ActionMenu
      label={`More actions for ${i.name.slice(0, 80) || "this"}`}
      heading={i.kind === "site" && <SiteAccess level={access?.level} />}
      groups={[
        path ? toOpen(path) : [],
        actions(
          shares && { id: "share", label: access ? "Change team access…" : "Share with team…", icon: Share2, reason, onSelect: () => onShare(i) },
          i.can_take_out && { id: "out", label: "Remove from project…", hint: "The item itself is not deleted", icon: X, onSelect: () => onTakeOut(i) },
        ),
      ]}
    />
  );
}
