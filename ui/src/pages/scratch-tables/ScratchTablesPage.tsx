import { useState } from "react";
import { Plus, Table2 } from "lucide-react";

import { useListViews } from "@/api/portal/hooks/listViews";
import { useTablePlaces } from "@/api/tables/make";
import { useScratchList } from "@/api/tables/scratch";
import { MakeTableSheet } from "@/components/tables/MakeTableSheet";
import { Button } from "@/components/ui/button";
import { ListPage } from "@/components/ui/list";
import type { ListView } from "@/components/ui/list-views";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { EMPTY_LIST } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { useAuthStore } from "@/stores/auth";
import { COLUMNS, filtersOf, rowOf } from "./list";
import { Parts } from "./Parts";
import { useKeeping } from "./useKeeping";
import { LIST, NEEDS_ATTENTION, pageOf, type Navigate } from "./words";

const LOOK = { q: EMPTY_LIST.q, sort: EMPTY_LIST.sort, flipped: EMPTY_LIST.flipped };

const viewsFor = (me: string): ListView[] => [
  { id: "attention", name: "Needs attention", look: { ...LOOK, filters: { state: NEEDS_ATTENTION } } },
  { id: "mine", name: "Made by me", look: { ...LOOK, filters: { made_by: [me] } } },
];

/** The tables that were made from files (#3430). */
export function ScratchTablesPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useScratchList(state);
  const me = useAuthStore((s) => s.user?.email ?? "");
  const admin = useAuthStore((s) => s.isAdmin());
  const views = useListViews("scratch-tables", viewsFor(me));
  const keep = useKeeping();
  const [making, setMaking] = useState(false);
  const makes = usePortalAccess().scratch_tables === "register";
  const canMake = useTablePlaces(makes).data?.some((p) => !p.reason) ?? false;
  return (
    <>
      <ListPage
        {...list}
        title="Scratch tables"
        nouns={["table", "tables"]}
        icon={Table2}
        intro="Tables made from files, so that people and assistants can ask questions about them. Everyone who has the connection can read them."
        state={state}
        onState={onState}
        startSort={{ key: "made", dir: "desc" }}
        nameLabel="Table"
        columns={COLUMNS}
        rowOf={rowOf(onNavigate, keep, admin)}
        wraps
        filters={filtersOf(list)}
        searchLabel="Search by table, file or person"
        views={views}
        parts={admin && <Parts at={LIST} onNavigate={onNavigate} />}
        action={canMake && <Button type="button" onClick={() => setMaking(true)}><Plus aria-hidden />Make a table</Button>}
        emptyTitle="There are no tables yet"
        empty={canMake ? "Choose a CSV, JSON lines or Parquet file, and make a table from it." : "When someone makes a table from a file, you find it here."}
      />
      {keep.question}
      {making && <MakeTableSheet onClose={() => setMaking(false)} onMade={(id) => onNavigate(pageOf(id))} />}
    </>
  );
}
