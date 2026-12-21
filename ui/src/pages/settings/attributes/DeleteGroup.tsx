import { useState } from "react";
import { Tags } from "lucide-react";
import { useDeleteGroup } from "@/api/portal/hooks/attributeAdmin";
import type { AttributeGroup } from "@/api/portal/hooks/attributes";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { errorText } from "@/pages/projects/projectFormat";
import { listed } from "./catalogWords";

const RED = "border-destructive text-destructive hover:text-destructive dark:border-destructive";

/** goesWith is what deleting a group takes with it, in a sentence or two. */
export function goesWith({ attributes }: Pick<AttributeGroup, "attributes">): string {
  const names = attributes.map((a) => a.label);
  if (names.length === 0) return "It has no attributes.";
  const goes = names.length === 1 ? `Its attribute, ${names[0]}, is deleted with it.` : `Its ${names.length} attributes, ${listed(names)}, are deleted with it.`;
  if (attributes.some((a) => (a.uses ?? 0) > 0)) return goes;
  const of = names.length === 1 ? "it" : names.length === 2 ? "either" : "any of them";
  return `${goes} No work holds a value of ${of}.`;
}

/**
 * useGroupDelete is a group's Delete group button, its confirmation, and what
 * refused it, for the group's panel to place (#3206).
 */
export function useGroupDelete(group: AttributeGroup, onDeleted: (label: string) => void) {
  const remove = useDeleteGroup();
  const [asking, setAsking] = useState(false);
  const button = (
    <Button size="sm" variant="outline" className={RED} aria-label={`Delete group ${group.label}`} onClick={() => setAsking(true)}>
      Delete group
    </Button>
  );
  const confirm = asking && (
    <Dialog open onOpenChange={(o) => !o && setAsking(false)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Delete {group.label}?</DialogTitle>
          <DialogDescription>{goesWith(group)} This cannot be undone.</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="ghost" onClick={() => setAsking(false)}>
            Cancel
          </Button>
          <Button
            variant="outline"
            className={RED}
            disabled={remove.isPending}
            onClick={() => remove.mutate(group.key, { onSuccess: () => onDeleted(group.label), onSettled: () => setAsking(false) })}
          >
            Delete group
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
  const refusal = remove.error && (
    <Alert variant="destructive">
      <AlertTitle>{group.label} was not deleted</AlertTitle>
      <AlertDescription>{errorText(remove.error, "The group could not be deleted")}</AlertDescription>
    </Alert>
  );
  return { button, confirm, refusal };
}

/** GroupDeleted says a group is gone, and from where. */
export function GroupDeleted({ label }: { label: string }) {
  return (
    <Alert role="status">
      <Tags />
      <AlertTitle>{label} was deleted.</AlertTitle>
      <AlertDescription>It is gone from this page, from Add attribute group on every kind of work, and from the filters.</AlertDescription>
    </Alert>
  );
}
