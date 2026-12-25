import { useState } from "react";
import { Folder, List, Pencil, Plus, Trash2 } from "lucide-react";

import { deleteGroup, useChangeGroups, usePromptGroups } from "@/api/prompts/collections";
import type { PromptGroup } from "@/api/prompts/types";
import { useNames } from "@/api/portal/hooks/names";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { KindPicture } from "@/components/ui/values";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { InnerLink } from "@/pages/connections/InnerLink";
import { quoted, type Navigate } from "../parts/words";

const FEW = 25;

/** The address of all prompts of one collection. */
export const toGroup = (id: string) => `/prompts?tab=collection&f.collection=${encodeURIComponent(id)}`;

interface Props {
  onNew: () => void;
  onEdit: (group: PromptGroup) => void;
  onNavigate: Navigate;
}

/** The collections, each with what belongs in it and how many prompts the reader sees there. */
export function CollectionsTab({ onNew, onEdit, onNavigate }: Props) {
  const { data, isPending, isError, refetch } = usePromptGroups();
  const [all, setAll] = useState(false);
  const [deleting, setDeleting] = useState<PromptGroup | null>(null);
  const groups = data?.data ?? [];
  const names = useNames(groups.map((g) => g.created_by));
  if (isPending) return <Card className="px-3.5"><LoadingRows /></Card>;
  if (isError) return <Card className="px-3.5"><NotLoaded what="The collections" onRetry={() => void refetch()} /></Card>;
  if (groups.length === 0) return <Card className="px-3.5"><Say icon={Folder} title="There are no collections yet" actions={<Button type="button" onClick={onNew}><Plus aria-hidden />New collection</Button>}>Make one for a team or a topic, then move prompts into it.</Say></Card>;
  const row = (group: PromptGroup) => <Row key={group.id} group={group} by={names[group.created_by.toLowerCase()] ?? group.created_by} onEdit={() => onEdit(group)} onDelete={() => setDeleting(group)} onNavigate={onNavigate} />;
  return (
    <Card className="gap-0 px-3.5 py-1">
      <ul className="divide-y">{(all ? groups : groups.slice(0, FEW)).map(row)}</ul>
      {groups.length > FEW && <Button type="button" variant="link" className="justify-self-start px-0" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${groups.length}`}</Button>}
      {deleting && <DeleteGroup group={deleting} onClose={() => setDeleting(null)} />}
    </Card>
  );
}

function Row({ group: g, by, onEdit, onDelete, onNavigate }: { group: PromptGroup; by: string; onEdit: () => void; onDelete: () => void; onNavigate: Navigate }) {
  const me = useAuthStore((s) => s.user?.email);
  const admin = useAuthStore((s) => s.isAdmin());
  const mine = g.created_by.toLowerCase() === me?.toLowerCase();
  const reason = mine || admin ? undefined : "Only the person who made it or an administrator can do this";
  return (
    <li className="flex items-start gap-2.5 py-2.5">
      <KindPicture icon={Folder} />
      <div className="grid min-w-0 flex-1 gap-0.5">
        <InnerLink to={toGroup(g.id)} go={onNavigate} className="min-w-11 justify-self-start font-semibold wrap-anywhere">{g.name}</InnerLink>
        {g.description && <span className="line-clamp-3 text-soft-foreground wrap-anywhere">{g.description}</span>}
        <span className="text-muted-foreground">{plural(g.prompt_count, "prompt")}, made by {mine ? "you" : by}</span>
      </div>
      <ActionMenu label={`More for ${g.name}`} groups={[[{ id: "open", label: "Show its prompts", icon: List, onSelect: () => onNavigate(toGroup(g.id)) }, { id: "edit", label: "Change…", icon: Pencil, reason, onSelect: onEdit }]]} destructive={[{ id: "delete", label: "Delete…", icon: Trash2, reason, onSelect: onDelete }]} />
    </li>
  );
}

function DeleteGroup({ group, onClose }: { group: PromptGroup; onClose: () => void }) {
  const remove = useChangeGroups(deleteGroup);
  const run = async () => {
    await remove.mutateAsync(group.id).catch((e: Error) => { throw new Error(`The collection was not deleted: ${e.message}`); });
    toast({ text: `${quoted(group.name)} is deleted` });
    onClose();
  };
  return (
    <ConfirmDialog
      open
      destructive
      onOpenChange={onClose}
      title={`Delete the collection ${nameInTitle(group.name, "collection")}?`}
      name={group.name}
      description={<p>All prompts in it stay, and are in no collection afterwards. This cannot be undone.</p>}
      confirmLabel="Delete the collection"
      cancelLabel="Cancel"
      onConfirm={run}
    />
  );
}
