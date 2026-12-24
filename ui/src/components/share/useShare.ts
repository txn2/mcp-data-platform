import { useMemo, useState } from "react";

import { usePortalChannels, useSharePersonas } from "@/api/portal/hooks";
import type { SharePermission } from "@/api/portal/types";
import { useAuthStore } from "@/stores/auth";
import { destinations } from "./destinations";
import { groupShares, recipientKey } from "./model";
import type { HasAccess } from "./recipients";
import { usePerson } from "./usePerson";
import { useShareData, type ShareKind } from "./useShareData";
import { useShareItem, type ShareItem } from "./useShareItem";
import { useShareRole, type ShareRole } from "./useShareRole";

export type ShareTarget = {
  type: ShareKind;
  id: string;
  /** What the title names. */
  name?: string;
  /** Who owns the item, for the first row of People with access. */
  ownerEmail?: string;
  /** The tile a post to a channel previews. */
  thumbnail?: string;
};

const ALREADY: Record<SharePermission, string> = { viewer: "Can view already", editor: "Can edit already" };

/** whyNot is why someone cannot be added here: they are the owner, the reader, or have access. */
function whyNot(owner: ReturnType<typeof useOwner>, has: HasAccess) {
  return (key: string): string | undefined => {
    if (key === `p:${owner.email.toLowerCase()}`) return "Owner";
    if (key === `p:${owner.reader.toLowerCase()}`) return "You";
    const now = has.get(key);
    return now && ALREADY[now];
  };
}

/** knownOf is what the page that opened the dialog told it, without what it left out. */
const knownOf = (given: Omit<ShareTarget, "type" | "id">) =>
  Object.fromEntries(Object.entries(given).filter(([, v]) => v !== undefined)) as Partial<ShareItem>;

/** useOwner is who owns the item, by name, and whether that is the reader. */
function useOwner(email: string) {
  const reader = useAuthStore((s) => s.user?.email) ?? "";
  const { name } = usePerson(email);
  return { email, name: name || email, you: email !== "" && reader.toLowerCase() === email.toLowerCase(), reader };
}

/** usePosting is where the owner of an asset or a file can post it. */
function usePosting(type: ShareKind, role: ShareRole | undefined) {
  const posts = type === "asset" || type === "resource";
  const channels = usePortalChannels(posts).data?.channels ?? [];
  const options = destinations(channels);
  return { channels, options, canPost: role === "owner" && posts && options.some((o) => !o.unavailable) };
}

/** useShare is everything the open dialog reads: the item, the reader's role on it, and who can open it. */
export function useShare(given: ShareTarget) {
  const { type, id, ...known } = given;
  const item = useShareItem(type, id, knownOf(known));
  const { role, sharing } = useShareRole(type, id);
  const data = useShareData(type, id, role === "owner" || role === "editor");
  const personas = useSharePersonas(true).data?.personas ?? [];
  const posting = usePosting(type, role);
  // What is still in force is read against when the dialog was opened.
  const [now] = useState(Date.now);
  const groups = useMemo(() => groupShares(data.shares, now), [data.shares, now]);
  const has = useMemo(() => new Map(groups.grants.map((g) => [recipientKey(g), g.permission])), [groups.grants]);
  const owner = useOwner(item.ownerEmail || sharing?.owner_email || "");
  return {
    type, id, name: item.name, thumbnail: item.thumbnail, role, sharing, data, groups, personas, now, owner, ...posting,
    /** General access is an asset's and a collection's, and the owner's to change. */
    general: role === "owner" && (type === "asset" || type === "collection"),
    whyNot: whyNot(owner, has),
  };
}

export type ShareState = ReturnType<typeof useShare>;
