import { useMemo } from "react";
import { Plus } from "lucide-react";

import { useWorkList, type WorkItem } from "@/api/portal/hooks/work";
import { Button } from "@/components/ui/button";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { EMPTY_LIST } from "@/lib/list";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { withNew } from "../frame/useAsked";
import { LinkTo, PartCard, PersonName } from "../parts";
import { toProject, toWork, type PartProps } from "../words";
import { sayNext } from "../work/workWords";

const NEXT = { ...EMPTY_LIST, sort: { key: "due", dir: "asc" as const }, filters: { state: ["todo", "blocked", "backlog"] } };
const SHUT = { ...EMPTY_LIST, filters: { state: ["closed"], closed: ["14d"] } };

/** How the work stands, and what comes next. Each number opens the work it counts. */
export function HowItGoes({ project, may, onNavigate }: PartProps) {
  const next = useWorkList(project.id, NEXT, { perPage: 4 }).query;
  const shut = useWorkList(project.id, SHUT, { perPage: 1 }).query;
  const work = toProject(project.id, "/work");
  const count = useMemo(() => new Map(next.data?.filters.state?.map((v) => [v.value, v.count])), [next.data]);
  const all = <Button type="button" variant="link" className="px-1" onClick={() => onNavigate(work)}>All work</Button>;
  if (!next.data) {
    return (
      <PartCard title="How it goes" side={all}>
        {next.isError ? <NotLoaded small what="The work" still="The rest of the project works." onRetry={() => void next.refetch()} /> : <LoadingRows rows={4} />}
      </PartCard>
    );
  }
  const closed = shut.data?.total ?? 0;
  if (next.data.total + closed === 0) {
    return (
      <PartCard title="How it goes">
        <NoWork first={next.data.all === 0} onAdd={may.write ? () => onNavigate(withNew(work, "item")) : undefined} />
      </PartCard>
    );
  }
  const numbers = [
    { n: project.late, words: "late", to: "?due=late", bad: project.late > 0 },
    { n: count.get("todo") ?? 0, words: "being done", to: "?view=list&state=todo" },
    { n: count.get("blocked") ?? 0, words: "blocked", to: "?view=list&state=blocked" },
    { n: closed, words: "closed in 14 days", to: "?view=list&state=closed" },
  ];
  return (
    <PartCard title="How it goes" side={all}>
      <ul className="flex flex-wrap gap-x-3.5 gap-y-1">
        {numbers.map(({ n, words, to, bad }) => (
          <li key={words}>
            <LinkTo to={work + to} onNavigate={onNavigate} className="gap-1 max-md:min-w-11">
              <b className={cn("text-base font-semibold", bad && "text-destructive")}>{sayCount(n)}</b> {words}
            </LinkTo>
          </li>
        ))}
      </ul>
      <ul className="grid grid-cols-[minmax(0,1fr)]">{next.data.items.map((x) => <NextRow key={x.id} item={x} onNavigate={onNavigate} />)}</ul>
    </PartCard>
  );
}

function NoWork({ first, onAdd }: { first: boolean; onAdd?: () => void }) {
  return (
    <>
      <p className="text-muted-foreground">No work is planned{first ? " yet" : ""}.</p>
      {onAdd && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={onAdd}><Plus aria-hidden />Add {first ? "the first" : "a"} work item</Button>}
    </>
  );
}

function NextRow({ item: x, onNavigate }: { item: WorkItem } & Pick<PartProps, "onNavigate">) {
  return (
    <li className="flex items-center gap-3 border-t py-1.5">
      <div className="min-w-0 flex-1">
        <LinkTo to={toWork(x.project, x.reference)} onNavigate={onNavigate} className="font-medium"><span className="line-clamp-2 wrap-anywhere">{x.title}</span></LinkTo>
        <p className="text-xs text-muted-foreground">{x.reference} · {x.assignee ? <PersonName email={x.assignee} /> : "Nobody yet"}</p>
      </div>
      <span className={cn("shrink-0 text-right text-xs max-md:max-w-40", x.late ? "font-medium text-destructive" : "text-muted-foreground")}>{sayNext(x)}</span>
    </li>
  );
}
