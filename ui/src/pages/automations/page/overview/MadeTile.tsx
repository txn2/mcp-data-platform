import { ClipboardList, File, Files, LayoutGrid, type LucideIcon } from "lucide-react";

import type { Overview, WrittenFile } from "@/api/automations/one";
import { useNewestSubmission } from "@/api/automations/submissions";
import { useHandlersOf } from "@/api/automations/of";
import { Button } from "@/components/ui/button";
import { LoadingRows } from "@/components/ui/say";
import { ItemLink, When } from "@/components/ui/values";
import { sayCount, sayWhen } from "@/lib/values";
import { linkTo } from "../../routes";
import { fileAddress } from "../../words";
import type { One } from "../useOne";
import { Tile } from "./Tile";

const ICON: Record<WrittenFile["kind"], LucideIcon> = { asset: File, resource: Files, collection: LayoutGrid };
const FEW = 2;

/** The files it wrote last. */
export function FilesTile({ one: { go, open }, overview }: { one: One; overview?: Overview }) {
  if (!overview) return <Tile title="Latest files"><LoadingRows rows={2} /></Tile>;
  const { files = [], file_count: all = files.length } = overview;
  if (files.length === 0) return <Tile title="Latest files" says="None yet">Files that it writes appear here.</Tile>;
  return (
    <Tile title="Latest files" buttons={all > FEW && <Button type="button" variant="link" className="px-0" onClick={() => open("files")}>Show all {sayCount(all)}</Button>}>
      <ul className="grid gap-1.5">
        {files.slice(0, FEW).map((f) => {
          const to = fileAddress(f);
          return (
            <li key={`${f.kind}-${f.id}`} className="flex items-center justify-between gap-3">
              <ItemLink icon={ICON[f.kind]} name={f.name} href={linkTo(to)} onOpen={() => go(to)} state={f.deleted ? "deleted" : undefined} />
              <span className="shrink-0 text-xs"><When at={f.written_at} /></span>
            </li>
          );
        })}
      </ul>
    </Tile>
  );
}

function FormLink({ id }: { id: string }) {
  const url = useHandlersOf(id).data?.handlers.find((h) => h.type === "form")?.page_url;
  return url && <Button asChild variant="link" className="px-0"><a href={url} target="_blank" rel="noopener noreferrer">Open the form</a></Button>;
}

/** What people sent with its form. */
export function SubmissionsTile({ one: { id, open } }: { one: One }) {
  const newest = useNewestSubmission(id, true).data;
  const total = newest?.total ?? 0;
  const last = newest?.items[0];
  return (
    <Tile
      title="Submissions"
      icon={ClipboardList}
      says={total ? `${sayCount(total)} in total` : "None yet"}
      buttons={
        <>
          {total > 0 && <Button type="button" variant="outline" onClick={() => open("submissions")}>Show them</Button>}
          <FormLink id={id} />
        </>
      }
    >
      {last ? `The newest came ${sayWhen(new Date(last.received_at))}.` : "What people send with the form appears here."}
    </Tile>
  );
}
