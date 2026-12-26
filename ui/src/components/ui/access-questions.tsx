import type { ReactNode } from "react";

import { ConfirmDialog } from "@/components/ConfirmDialog";
import { nameOf, type Access, type AccessRole } from "@/lib/access";

/** What is asked before access changes in a way that matters. */
export type Asking = { ask: "remove"; a: Access } | { ask: "last"; a: Access } | { ask: "lower"; a: Access; role: string } | null;

interface Shared {
  a: Access;
  open: true;
  onOpenChange: (open: boolean) => void;
}

const Points = ({ lines }: { lines: ReactNode[] }) => <ul className="grid list-disc gap-1 pl-5 wrap-anywhere">{lines.map((l, i) => <li key={i}>{l}</li>)}</ul>;

function Remove({ a, what, losing, onRemove, ...shared }: Shared & { what: string; losing: (a: Access) => ReactNode[]; onRemove: (a: Access) => Promise<void> }) {
  const words = a.you ? { title: `Leave ${what}?`, confirmLabel: "Leave", busyLabel: "Leaving…" } : { title: `Remove ${nameOf(a)}?`, confirmLabel: "Remove", busyLabel: "Removing…" };
  return <ConfirmDialog {...shared} {...words} destructive description={<Points lines={losing(a)} />} onConfirm={() => onRemove(a)} />;
}

function Last({ a, list, top, ...shared }: Shared & { list: Access[]; top: AccessRole }) {
  const through = list.filter((x) => x.via && x.role === top.value).map(nameOf);
  const persona = list.some((x) => !x.via && x.kind === "persona" && x.role === top.value);
  return (
    <ConfirmDialog
      {...shared}
      blocked
      cancelLabel="OK"
      title={`${a.you ? "You are" : `${nameOf(a)} is`} the only ${top.label.toLowerCase()} with direct access`}
      description={
        <>
          {through.length > 0 && <>{through.join(", ")} can also manage this, but only through a persona or project. </>}
          {persona && <>A persona with the role {top.label} is not sufficient. </>}
          At least one person must be {top.needed}. Make someone else {top.needed} first.
        </>
      }
    />
  );
}

export function AccessQuestions({ asking, what, list, roles, losing, onClose, onRemove, onLower }: {
  asking: Asking;
  what: string;
  list: Access[];
  roles: AccessRole[];
  losing: (a: Access) => ReactNode[];
  onClose: () => void;
  onRemove: (a: Access) => Promise<void>;
  onLower: (a: Access, role: string) => void;
}) {
  if (!asking) return null;
  const shared: Shared = { a: asking.a, open: true, onOpenChange: (open) => { if (!open) onClose(); } };
  if (asking.ask === "remove") return <Remove {...shared} what={what} losing={losing} onRemove={onRemove} />;
  if (asking.ask === "last") return <Last {...shared} list={list} top={roles[0]!} />;
  const { a, role } = asking;
  const label = roles.find((r) => r.value === role)?.label ?? role;
  return <ConfirmDialog {...shared} title={`Change your role to ${label}?`} confirmLabel="Change role" description="You will no longer be able to add people or undo this change." onConfirm={() => onLower(a, role)} />;
}
