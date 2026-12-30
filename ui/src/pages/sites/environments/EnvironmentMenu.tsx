import { ArrowRight, ArrowRightLeft, Ban, Camera, CircleCheck, Image, Pencil, Settings, Share2, SquareCheck, Trash2, Undo2 } from "lucide-react";

import { useSiteDone } from "@/api/sites/base";
import { useChangeEnvironment } from "@/api/sites/environments";
import { DEV, mayChange, statusOf, type Site, type SiteEnvironment } from "@/api/sites/site";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { toast } from "@/lib/toast";
import { sayCount } from "@/lib/values";
import { useSiteDialog, type DialogKind } from "../frame/dialogs";
import { wordsOf } from "../words";
import { useAnotherPicture } from "./anotherPicture";

const FIXED = "The dev and prod environments are required";
const EMPTY = "No release yet";

type Open = (kind: DialogKind) => () => void;

function settingsOf(e: SiteEnvironment, open: Open): Action[] {
  return [
    { id: "share", label: "Share…", icon: Share2, onSelect: open("share") },
    { id: "settings", label: "Settings…", icon: Settings, onSelect: open("settings") },
    { id: "rollback", label: "Roll back…", icon: Undo2, reason: e.release < 2 ? "No earlier release" : undefined, onSelect: open("rollback") },
  ];
}

function looksOf(e: SiteEnvironment, open: Open): Action[] {
  const reason = e.release ? undefined : EMPTY;
  return [
    { id: "capture", label: "Take a screenshot…", icon: Camera, reason, onSelect: open("capture") },
    { id: "addresses", label: "Check a list of addresses…", icon: SquareCheck, reason, onSelect: open("addresses") },
  ];
}

/** What visitors get instead of the website. dev has no visitors. */
function visitorsOf(e: SiteEnvironment, open: Open, onOnline: () => void): Action[] {
  if (e.name === DEV) return [];
  const status = statusOf(e);
  return [
    status === "offline" ? { id: "online", label: "Bring online", icon: CircleCheck, onSelect: onOnline } : { id: "offline", label: "Take offline…", icon: Ban, onSelect: open("offline") },
    { id: "redirect", label: status === "redirect" ? "Change redirect…" : "Redirect to another website…", icon: ArrowRight, onSelect: open("redirect") },
  ];
}

/** What is done less often with an environment. */
export function EnvironmentMenu({ site, environment: e }: { site: Site; environment: SiteEnvironment }) {
  const ask = useSiteDialog();
  const change = useChangeEnvironment(site.name);
  const done = useSiteDone(site.name);
  const again = useAnotherPicture(site, e);
  const open: Open = (kind) => () => ask({ kind, environment: e.name });
  const menu = { label: `More actions for ${e.name}`, heading: e.name };
  if (!mayChange(site)) return <ActionMenu {...menu} groups={[looksOf(e, open)]} />;
  const said = e.release ? `${e.name} is online with release ${sayCount(e.release)}` : `${e.name} is online. It has no release yet.`;
  const online = () => change.mutate({ name: e.name, status: "online" }, { onSuccess: (a) => done(said, a.undo), onError: (x) => toast({ text: `${e.name} could not be brought online. ${wordsOf(x)}` }) });
  const picture: Action[] = again ? [{ id: "picture", label: "Create preview again", icon: Image, reason: again.busy ? "A new preview is being created" : undefined, onSelect: again.ask }] : [];
  const fixed = [0, site.environments.length - 1].includes(site.environments.indexOf(e)) ? FIXED : undefined;
  const move: Action[] = !fixed && site.environments.length > 3 ? [{ id: "move", label: "Move…", icon: ArrowRightLeft, onSelect: open("move") }] : [];
  const place: Action[] = [...move, { id: "rename", label: "Rename…", icon: Pencil, reason: fixed, onSelect: open("rename") }];
  return (
    <ActionMenu
      {...menu}
      groups={[settingsOf(e, open), [...looksOf(e, open), ...picture], visitorsOf(e, open, online), place].filter((g) => g.length > 0)}
      destructive={[{ id: "remove", label: "Remove…", icon: Trash2, reason: fixed, onSelect: open("remove") }]}
    />
  );
}
