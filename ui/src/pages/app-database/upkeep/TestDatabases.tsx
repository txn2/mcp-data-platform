import { useState } from "react";
import { CircleCheck } from "lucide-react";

import { useRemoveTestDatabases, useTestDatabases, type TestLeftovers } from "@/api/admin/hooks";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Part } from "../Part";
import { Button } from "@/components/ui/button";
import { Note, NotLoaded, Loading } from "@/components/ui/say";
import { IN_LINE } from "@/components/ui/in-text";
import { When } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { Few, withCount } from "@/pages/connections/parts";
import { spell } from "../words";

const FEW = 3;
const TITLE = "Test databases";

function NoneLeft({ left: { limit }, here }: { left: TestLeftovers; here: boolean }) {
  return (
    <>
      <p className="flex items-center gap-1.5"><CircleCheck aria-hidden className="size-4 text-ok" />No leftover test databases</p>
      <p className="text-xs text-muted-foreground">Tests of automations create a database on {here ? "this" : "that"} server and delete it afterwards. Tests stop when {limit} databases could not be deleted.</p>
    </>
  );
}

/** Deleting some and not others is said as what it is. */
function useDelete(name: string, before: number) {
  const remove = useRemoveTestDatabases(name);
  const [problem, setProblem] = useState<{ tone: "warn" | "error"; title: string; text: string } | null>(null);
  const run = async () => {
    setProblem(null);
    try {
      const { databases, error } = await remove.mutateAsync();
      const still = databases.length;
      if (still === 0) toast({ text: `${plural(before, "test database")} deleted` });
      else if (still < before) setProblem({ tone: "warn", title: `${before - still} of ${before} were deleted.`, text: `${still} ${still === 1 ? "is" : "are"} still in use.` });
      else setProblem({ tone: "error", title: "The test databases could not be deleted.", text: error ? "" : "They are still in use." });
    } catch {
      setProblem({ tone: "error", title: "The test databases could not be deleted.", text: "The database did not respond." });
    }
  };
  return { run, busy: remove.isPending, problem };
}

/** That some are left, and what it means for the tests. */
function LeftNote({ left: { databases, limit, stopped, error } }: { left: TestLeftovers }) {
  const couldNot = `${plural(databases.length, "test database")} could not be deleted`;
  return (
    <>
      <Note tone={stopped ? "error" : "warn"} title={stopped ? "Tests of automations are stopped." : `${couldNot}.`}>
        {stopped ? `${couldNot}. The limit is ${limit}. Tests start again when there are fewer.` : `Tests stop at ${limit}.`}
      </Note>
      {error && <><p>Database error:</p><pre className="max-h-40 overflow-auto rounded-md bg-muted px-3 py-2 font-mono text-code whitespace-pre-wrap wrap-anywhere">{error}</pre></>}
    </>
  );
}

function Leftovers({ name, left, canDelete }: { name: string; left: TestLeftovers; canDelete: boolean }) {
  const [asked, setAsked] = useState(false);
  const { databases: all, tried_at: tried, every_seconds: every } = left;
  const count = all.length;
  const { run, busy, problem } = useDelete(name, count);
  const them = count === 1 ? "it" : "them";
  return (
    <>
      <LeftNote left={left} />
      <Few items={all} few={FEW} label={TITLE} idOf={(d) => d.name}>
        {(d) => (
          <li className="border-b py-2 last:border-b-0">
            <code className="text-code wrap-anywhere">{d.name}</code>
            <span className="block text-xs text-muted-foreground">{formatBytes(d.size_bytes)}, created <When at={d.created_at} className={IN_LINE} />{d.half_removed && ", partly deleted"}</span>
          </li>
        )}
      </Few>
      {problem && <Note tone={problem.tone} title={problem.title}>{problem.text}</Note>}
      <div className="flex flex-wrap items-center gap-3">
        {canDelete && <Button variant="outline" disabled={busy} onClick={() => setAsked(true)}>{busy ? "Deleting…" : `Delete ${them} now…`}</Button>}
        <span className="min-w-0 flex-1 basis-60 text-xs text-muted-foreground">{formatBytes(all.reduce((sum, d) => sum + d.size_bytes, 0))} in total. The portal tries again every {spell(every)}{tried && <>, last <When at={tried} className={IN_LINE} /></>}.</span>
      </div>
      {asked && (
        <ConfirmDialog
          open
          onOpenChange={(open) => !open && setAsked(false)}
          title={`Delete ${plural(count, "test database")}?`}
          description="These databases were created for tests of automations and contain only test data. They are not used by applications. This cannot be undone."
          confirmLabel={`Delete ${them}`}
          destructive
          onConfirm={() => { setAsked(false); void run(); }}
        />
      )}
    </>
  );
}

/** Databases that tests of automations made on this server and could not delete. */
export function TestDatabasesCard({ name, canDelete }: { name: string; canDelete: boolean }) {
  const read = useTestDatabases(name);
  const left = read.data;
  if (!left) return <Part title={TITLE}>{read.isError ? <NotLoaded small what="The leftover test databases" onRetry={() => void read.refetch()} /> : <Loading />}</Part>;
  const here = left.connection === name;
  return (
    <Part title={withCount(TITLE, left.databases.length)}>
      {!here && <p className="text-muted-foreground">Tests of this connection use the server of <b>{left.connection}</b>.</p>}
      {left.databases.length === 0 ? <NoneLeft left={left} here={here} /> : <Leftovers name={name} left={left} canDelete={canDelete} />}
    </Part>
  );
}
