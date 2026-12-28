import { ArrowRight, Ban, CircleCheck, CircleDashed, Copy, ExternalLink, FolderPlus, GitBranch, Globe, Link, Pencil, Trash2 } from "lucide-react";

import { DEV, environmentOf, mayChange, PROD, statusOf, type Site, type SiteEnvironment } from "@/api/sites/site";
import { useName } from "@/api/portal/hooks/names";
import { StarOf } from "@/components/library/StarOf";
import { PageHeader } from "@/components/patterns/PageHeader";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { externalLinkProps } from "@/lib/assetLinks";
import { copyLink } from "@/lib/copyLink";
import { useBackLabel, goBack } from "@/lib/goBack";
import { useAuthStore } from "@/stores/auth";
import { asSentence, bareAddress, type Navigate } from "../words";
import { useSiteDialog } from "./dialogs";

// The top of every page of a site (#3380): whether visitors see it, where, and
// the one button that opens it.

/** Somebody's name in a sentence, and "you" for the reader. */
export function useNameOf(email: string | undefined) {
  const name = useName(email ?? "");
  const me = useAuthStore((s) => s.user?.email);
  if (!email) return "someone";
  return email === me ? "you" : (name ?? email);
}
export function PersonName({ email, start }: { email?: string; /** It begins a sentence. */ start?: boolean }) {
  const name = useNameOf(email);
  return <bdi>{start && (name === "you" || name === "someone") ? asSentence(name) : name}</bdi>;
}

const WORDS = { offline: "is offline", redirect: "redirects", online: "" };

/** Those that show visitors something else than the website, prod first. */
function awayOf(away: SiteEnvironment[]) {
  const said = away.map((e) => `${e.name} ${WORDS[statusOf(e)]}`);
  const off = away.map((e) => statusOf(e) === "offline");
  return {
    text: away.length > 2 ? `${said[0]}, ${away.length - 1} more environments need attention` : said.join(", "),
    icon: off[0] ? Ban : ArrowRight, look: off.includes(true) ? "text-destructive" : "text-warn",
  };
}

function stateOf(site: Site) {
  const away = site.environments.filter((e) => statusOf(e) !== "online").reverse();
  if (away.length > 0) return awayOf(away);
  if ((environmentOf(site, PROD) ?? site.environments[site.environments.length - 1])?.release) return { text: "Online", icon: CircleCheck, look: "text-ok" };
  return { text: environmentOf(site, DEV)?.release ? "Not in prod yet" : "Nothing published yet", icon: CircleDashed, look: "text-muted-foreground" };
}

/** Where "Open website" leads: the main address, or dev while nothing else is there. */
export function openAddress(site: Site): string {
  if (environmentOf(site, site.main_environment)?.release && site.address) return site.address;
  const shown = [...site.environments].reverse().find((e) => e.release > 0);
  return shown ? (site.addresses[shown.name] ?? "") : "";
}

function useMenu(site: Site): { groups: Action[][]; destructive: Action[] } {
  const ask = useSiteDialog();
  const change = mayChange(site);
  const on = (when: boolean, ...actions: Action[]) => (when ? actions : []);
  return {
    groups: [
      [
        ...on(change && !site.branch, { id: "branch", label: "New branch…", icon: GitBranch, hint: "A separate copy for larger changes", onSelect: () => ask({ kind: "branch" }) }),
        ...on(change, { id: "copy", label: "Copy an existing website…", icon: Globe, hint: "Import the pages of a website that is online", onSelect: () => ask({ kind: "copy" }) }),
        ...on(site.permissions.manage, { id: "like", label: "Duplicate site…", icon: Copy, hint: "Create a new site with the same files", onSelect: () => ask({ kind: "like" }) }),
      ],
      [
        ...on(site.permissions.own && change, { id: "about", label: "Edit description and owner…", icon: Pencil, onSelect: () => ask({ kind: "about" }) }),
        { id: "project", label: "Add to project…", icon: FolderPlus, onSelect: () => ask({ kind: "project" }) },
        { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(window.location.pathname + window.location.search) },
      ],
    ].filter((g) => g.length > 0),
    destructive: on(site.permissions.delete, { id: "delete", label: "Delete…", icon: Trash2, onSelect: () => ask({ kind: "delete" }) }),
  };
}

export function SiteHead({ site, onNavigate }: { site: Site; onNavigate: Navigate }) {
  const { text, icon: Sign, look } = stateOf(site);
  const address = openAddress(site);
  const away = externalLinkProps(address);
  const menu = useMenu(site);
  const owner = useNameOf(site.owner_email);
  return (
    <PageHeader
      backLabel={useBackLabel("Sites")}
      onBack={() => goBack(onNavigate, "/sites")}
      title={site.name}
      marks={<StarOf kind="site" id={site.name} />}
      subtitle={
        <p className="flex flex-wrap items-center gap-x-3 gap-y-0.5">
          <span className={`inline-flex items-center gap-1.25 font-medium ${look}`}><Sign aria-hidden className="size-3.5 shrink-0" />{text}</span>
          {address && <span className="wrap-anywhere">{bareAddress(address)}</span>}
          <span>Owner: {owner}</span>
        </p>
      }
      actions={
        <>
          {away.target && <Button asChild variant="outline"><a href={address} {...away}><ExternalLink aria-hidden />Open website<span className="sr-only">, opens in a new tab</span></a></Button>}
          <ActionMenu label="More actions" {...menu} />
        </>
      }
    />
  );
}

