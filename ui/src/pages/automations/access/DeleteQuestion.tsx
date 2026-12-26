import { useGrants } from "@/api/automations/access";
import { useLibraryUsers } from "@/api/automations/libraries";
import { deleteAutomation, useOverview, useWork } from "@/api/automations/one";
import { useRunCount } from "@/api/automations/runs";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { EMPTY_LIST } from "@/lib/list";
import { toast } from "@/lib/toast";
import { plural, sayCount } from "@/lib/values";
import type { One } from "../page/useOne";
import { HANDLER, quoted, saySchedule, titleOf, whyNot } from "../words";

/** Automations load it, so it stays. */
function InUse({ one, onClose }: { one: One; onClose: () => void }) {
  const users = useLibraryUsers(one.id, EMPTY_LIST);
  const names = users.rows.map((u) => `${titleOf(u)}, version ${sayCount(u.version)}`);
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title="This library cannot be deleted"
      description={<p>{plural(users.total || names.length, "automation")} {users.total === 1 ? "uses" : "use"} it. Change {users.total === 1 ? "it" : "them"} first.</p>}
      affected={names.length > 0 ? { label: "Used by", items: names } : undefined}
      blocked
      cancelLabel="Close"
      other={{ label: "Show the automations", onPress: () => one.open("used-by") }}
    />
  );
}

const startsOf = ({ row }: One): string | undefined => {
  const all = [...row.schedules.map(saySchedule), ...row.starts.filter((s) => s.type !== "schedule").map((s) => HANDLER[s.type].name)];
  if (all.length === 0) return undefined;
  const form = row.form ? ". The form no longer opens" : "";
  return all.length > 3 ? `The ${all.length} things that start it, such as ${quoted(all[0]!, 70)}${form}` : `What starts it: ${all.join(", ")}${form}`;
};

/** What goes with it. */
function useLost(one: One): string[] {
  const { id, row, full } = one;
  const runs = useRunCount(id, !row.library).data ?? 0;
  const grants = useGrants(id, !row.library).data?.total ?? 0;
  return [
    `The code and ${row.version === 1 ? "its only version" : `all ${sayCount(row.version)} versions`}`,
    runs > 0 && (runs === 1 ? "The one run, with its messages" : `The list of ${sayCount(runs)} runs, with their messages`),
    startsOf(one),
    Boolean(full.contract.state?.revision) && "Its memory between runs",
    grants > 0 && `The access of ${plural(grants, "persona, key or role", "personas, keys and roles")}`,
  ].filter((l): l is string => Boolean(l));
}

function Rest({ one: { id, row } }: { one: One }) {
  const files = useOverview(id).data?.file_count ?? 0;
  return (
    <>
      {files > 0 && <p>The {plural(files, "file")} it wrote {files === 1 ? "stays" : "stay"}.</p>}
      {row.state === "running" && <p>It is running now. Changes already made by this run are kept.</p>}
      {row.projects.length > 0 && <p>It is in {row.projects.length === 1 ? `the project ${quoted(row.projects[0]!.name)}` : `${row.projects.length} projects`} and disappears there too.</p>}
    </>
  );
}

function Sure({ one, onClose }: { one: One; onClose: () => void }) {
  const { id, row, base, go } = one;
  const lost = useLost(one);
  const work = useWork();
  const name = titleOf(row);
  const yes = async () => {
    const refused = await work.mutateAsync(() => deleteAutomation(id)).then(() => null, (err: unknown) => err);
    if (refused) throw new Error(`It was not deleted. ${whyNot(refused)}`);
    onClose();
    go(base, { replace: true });
    toast({ text: `${quoted(name)} is deleted` });
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Delete ${quoted(name, 80)}?`}
      description={<div className="grid gap-2"><p>This cannot be undone. These are deleted:</p><ul className="list-disc pl-5 wrap-anywhere">{lost.map((l) => <li key={l}>{l}</li>)}</ul><Rest one={one} /></div>}
      destructive
      typeName
      name={name}
      confirmLabel={row.library ? "Delete the library" : "Delete the automation"}
      busyLabel="Deleting…"
      onConfirm={yes}
    />
  );
}

/** Says what goes with it before anything is deleted, and what keeps a library from being deleted. */
export function DeleteQuestion(props: { one: One; onClose: () => void }) {
  const used = useOverview(props.one.id).data?.used_by ?? 0;
  return props.one.row.library && used > 0 ? <InUse {...props} /> : <Sure {...props} />;
}
