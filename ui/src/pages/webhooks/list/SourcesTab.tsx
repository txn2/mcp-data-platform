import { useState } from "react";
import { Webhook } from "lucide-react";

import { useSources, type ListedSource } from "@/api/admin/hooks/webhookList";
import { ListPage } from "@/components/ui/list";
import { isNarrowed } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { SilenceSheet } from "../shared/SilenceSheet";
import { TurnOff, useTurnOn } from "../shared/TurnOff";
import { COLUMNS, filtersOf, rowOf, type RowDoing } from "./sourceRows";
import { Trouble, TroubleLine } from "./Trouble";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;
type Asked = { what: "silence" | "off"; source: ListedSource } | null;

/** Everything that events come from, the ones with a problem first. */
export function SourcesTab({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useSources(state);
  const [trouble, setTrouble] = useState(false);
  const [asked, setAsked] = useState<Asked>(null);
  const turnOn = useTurnOn();
  const close = () => setAsked(null);
  const doing: RowDoing = { go: onNavigate, silence: (source) => setAsked({ what: "silence", source }), off: (source) => setAsked({ what: "off", source }), on: turnOn.run };
  return (
    <>
      <ListPage
        {...list}
        within="bar"
        title="Sources"
        holds="sources"
        nouns={["source", "sources"]}
        icon={Webhook}
        state={state}
        onState={onState}
        startSort={{ key: "state", dir: "asc" }}
        columns={COLUMNS}
        rowOf={(s) => rowOf(s, doing)}
        wraps
        filters={filtersOf(list)}
        searchLabel="Search by name, table or project"
        heed={!isNarrowed(state) && <TroubleLine open={trouble} onOpen={setTrouble} />}
        notes={!isNarrowed(state) && trouble && <Trouble go={onNavigate} />}
        empty="Add a source for each system, mailbox or database that sends events to this portal. Sources for forms are created automatically."
      />
      {asked?.what === "silence" && <SilenceSheet source={asked.source} onClose={close} />}
      {asked?.what === "off" && <TurnOff source={asked.source} onClose={close} />}
    </>
  );
}
