import type { AssetGroup, GroupMember } from "@/api/portal/hooks/duplicateGroups";

// What the page of possible duplicates reads from a group.

const time = (m: GroupMember) => new Date(m.updated_at).getTime();

/** The most opened first, then the last changed: the first is the one to keep until the reader says otherwise. */
export const inOrder = ({ members }: AssetGroup): GroupMember[] => [...members].sort((a, b) => b.opens - a.opens || time(b) - time(a));

/** The one that is ahead of all others, or nothing when two are level. */
function ahead(members: GroupMember[], by: (m: GroupMember) => number): string | undefined {
  const most = Math.max(...members.map(by));
  const first = members.filter((m) => by(m) === most);
  return first.length === 1 ? first[0]!.id : undefined;
}

export const signsOf = (members: GroupMember[]) => ({ openedMost: ahead(members, (m) => m.opens), changedLast: ahead(members, time) });

/** "the other", "the other 3" */
export const theOthers = (n: number) => (n === 1 ? "the other" : `the other ${n}`);
