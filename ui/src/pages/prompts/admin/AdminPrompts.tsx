import { useState } from "react";
import { MessageSquareText, Plus, Trash2 } from "lucide-react";

import { useNames } from "@/api/portal/hooks/names";
import { usePromptList } from "@/api/prompts/prompts";
import type { PromptRow } from "@/api/prompts/types";
import { AttributeChips } from "@/components/attributes/AttributeChips";
import { AttributeFilter } from "@/components/attributes/AttributeFilter";
import { byAttributes } from "@/components/attributes/termList";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { ListPage } from "@/components/ui/list";
import type { ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { sayCount } from "@/lib/values";
import { useChosen } from "@/pages/automations/parts/useChosen";
import { useAuthStore } from "@/stores/auth";
import { attributeColumns } from "../list/columns";
import { promptFilters } from "../list/filters";
import { usePersonaNames } from "../parts/usePersonaNames";
import { PORTAL, PROMPTS, type Navigate } from "../parts/words";
import { useAdminAddress, type Show } from "./address";
import { bulkActions } from "./bulkActions";
import { everyColumns, requestColumns } from "./columns";
import { Requests } from "./Requests";
import { adminRow } from "./row";
import { Sheets, type Doing } from "./Sheets";
import { useBulk } from "./useBulk";

const EMPTY: Record<Show, { title: string; text: string }> = {
  all: { title: "No prompts yet", text: "Prompts that people write appear here. You can write one for everyone." },
  requests: { title: "No requests to decide", text: "When someone asks to offer a prompt to others, or changes the text of an approved one, it appears here." },
  "owner-left": { title: "No prompt has an owner who left", text: "When someone leaves, their prompts are listed here until they get a new owner." },
};

const LABELS: Record<Show, string> = { all: "All", requests: "Requests", "owner-left": "Owner has left" };

function Parts({ show, counts, onShow }: { show: Show; counts: Partial<Record<string, number>>; onShow: (show: Show) => void }) {
  const options = (Object.keys(LABELS) as Show[]).map((value) => ({ value, label: LABELS[value], text: `${LABELS[value]}${counts[value] === undefined ? "" : ` ${sayCount(counts[value])}`}` }));
  return <SegmentedControl label="Which prompts" value={show} onChange={onShow} options={options} />;
}

/** Whose prompts these are, by name. */
function useNaming(rows: PromptRow[]) {
  const names = useNames(rows.map((r) => r.owner));
  const ownerOf = (p: PromptRow) => (p.system ? PORTAL : (names[p.owner.toLowerCase()] ?? (p.owner || "Not known")));
  return { ownerOf, personaOf: usePersonaNames() };
}

const OLDEST = { key: "asked", dir: "asc" } as const;
const BY_NAME = { key: "name", dir: "asc" } as const;

function usePrompts(own: ReturnType<typeof useAdminAddress>, state: ListState) {
  const requests = own.show === "requests";
  const { list, shows, used } = usePromptList({ state: requests && !state.sort ? { ...state, sort: OLDEST } : state, show: own.show, attributes: own.terms, admin: true });
  const naming = useNaming(list.rows);
  const me = useAuthStore((s) => s.user?.email);
  return {
    list, shows, used, naming, requests,
    columns: [...(requests ? requestColumns(naming) : everyColumns(naming, used)), ...attributeColumns(list.rows)],
    filters: promptFilters({ choices: list.choices, personaOf: naming.personaOf, me, used, status: true, everyone: true }),
  };
}

/** Every prompt with its owner, and the requests to decide (#3451). */
export function AdminPrompts({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const own = useAdminAddress(currentPath, onNavigate);
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const { list, shows, used, naming, requests, columns, filters } = usePrompts(own, state);
  const chosen = useChosen(list.rows);
  const [doing, setDoing] = useState<Doing | null>(null);
  const bulk = useBulk(() => { setDoing(null); chosen.onChange(new Set()); });
  const { title, text } = EMPTY[own.show];

  return (
    <>
      <ListPage
        {...list}
        title="Prompts"
        nouns={PROMPTS}
        icon={MessageSquareText}
        intro="The prompts of all people on this platform."
        state={state}
        onState={onState}
        startSort={requests ? OLDEST : BY_NAME}
        wraps
        columns={columns}
        rowOf={(p) => adminRow(p, { ...naming, used, requests, onNavigate, onRead: () => own.onOpened(p.id), onSheet: (what) => setDoing({ what, rows: [p] }), onNow: bulk.now })}
        searchLabel="Search all prompts"
        parts={<Parts show={own.show} counts={shows} onShow={own.onShow} />}
        filters={filters}
        tools={<AttributeFilter kind="prompt" terms={own.terms} onChange={own.onTerms} total={list.total} />}
        narrowedBy={byAttributes(own.terms, own.onTerms)}
        notes={<>
          {!used && <p className="text-muted-foreground">Runs and last run are not known yet.</p>}
          <AttributeChips kind="prompt" terms={own.terms} onChange={own.onTerms} />
        </>}
        selection={requests ? undefined : {
          ids: chosen.ids, onChange: chosen.onChange, max: chosen.max,
          actions: bulkActions(chosen.chosen(), (what) => setDoing({ what, rows: chosen.chosen() }), bulk.now),
          destructive: [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => setDoing({ what: "delete", rows: chosen.chosen() }) }],
        }}
        action={<Button type="button" onClick={() => onNavigate("/admin/prompts/new")}><Plus aria-hidden />New prompt</Button>}
        emptyTitle={title}
        empty={text}
      />
      {doing && <Sheets doing={doing} personaOf={naming.personaOf} onClose={() => setDoing(null)} onDone={() => { setDoing(null); chosen.onChange(new Set()); }} />}
      {own.opened && <Requests own={own} state={state} personaOf={naming.personaOf} onNavigate={onNavigate} />}
    </>
  );
}
