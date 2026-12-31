import { useState } from "react";
import { ClipboardList, Plus } from "lucide-react";

import { useAdminLogs, type LogsSettings } from "@/api/admin/hooks/logs";
import type { Log } from "@/api/portal/hooks/logs";
import { sayEntries, TARGET_WORDS } from "@/components/logs/logWords";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Say } from "@/components/ui/say";
import { SettingsSection } from "@/components/ui/settings-section";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useIsMobile } from "@/hooks/useIsMobile";
import { sayCount } from "@/lib/values";
import { LogEditor } from "./LogEditor";

/** The logs of the deployment, and the one that is set up (#3712). */
export function Logs() {
  const { data, isError, refetch } = useAdminLogs();
  const [open, setOpen] = useState<{ key?: string } | null>(null);
  const log = data?.logs.find((l) => l.key === open?.key);
  if (data && open && (log || !open.key)) return <LogEditor key={open.key} settings={data} log={log} onClose={() => setOpen(null)} />;
  const top = { title: "Logbooks", about: "What people record on projects, epics and work items, such as hours, expenses or sign-offs." };
  if (!data) return <SettingsSection {...top} load={isError ? "failed" : "loading"} onAgain={() => void refetch()}>{null}</SettingsSection>;
  const add = <Button type="button" onClick={() => setOpen({})}><Plus aria-hidden />New logbook</Button>;
  if (data.logs.length === 0) return <SettingsSection {...top}><Say icon={ClipboardList} title="No logbooks yet" actions={add}>A logbook holds what people record over and over, such as hours, expenses or sign-offs. Each entry has a person, a day and the fields that you choose.</Say></SettingsSection>;
  return <SettingsSection {...top} actions={add}><List of={data} onOpen={(key) => setOpen({ key })} /></SettingsSection>;
}

function List({ of: { logs }, onOpen }: { of: LogsSettings; onOpen: (key: string) => void }) {
  if (useIsMobile()) return <Card className="gap-0 overflow-clip py-0"><ul className="divide-y">{logs.map((l) => <Line key={l.key} log={l} onOpen={() => onOpen(l.key)} />)}</ul></Card>;
  return (
    <Card className="gap-0 overflow-clip py-0">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Logbook</TableHead>
            <TableHead>Fields</TableHead>
            <TableHead>Recorded on</TableHead>
            <TableHead>Projects</TableHead>
            <TableHead className="text-right">Entries</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>{logs.map((l) => <Row key={l.key} log={l} onOpen={() => onOpen(l.key)} />)}</TableBody>
      </Table>
    </Card>
  );
}

interface LogProps {
  log: Log;
  onOpen: () => void;
}

const Name = ({ log: l, onOpen }: LogProps) => (
  <>
    <Button type="button" variant="link" size="text" wrap className="block text-left font-medium max-md:min-h-11" onClick={onOpen}>{l.label}</Button>
    {l.description && <span className="block text-xs text-muted-foreground">{l.description}</span>}
  </>
);

const FieldNames = ({ log: l }: { log: Log }) => <span className="flex flex-wrap gap-1">{l.fields.filter((f) => !f.retired).map((f) => <span key={f.key} className="rounded-sm bg-muted px-1.5 text-xs wrap-anywhere">{f.label}</span>)}</span>;

/** A log on a phone. */
const Line = (props: LogProps) => (
  <li className="grid grid-cols-[minmax(0,1fr)] gap-1 px-3 py-2 wrap-anywhere">
    <div><Name {...props} /></div>
    <FieldNames log={props.log} />
    <span className="text-xs text-muted-foreground">{sayEntries(props.log.entries ?? 0)}</span>
  </li>
);

function Row(props: LogProps) {
  const { log: l } = props;
  return (
    <TableRow>
      <TableCell className="min-w-44 align-top whitespace-normal wrap-anywhere"><Name {...props} /></TableCell>
      <TableCell className="min-w-40 align-top whitespace-normal"><FieldNames log={l} /></TableCell>
      <TableCell className="align-top">{l.on.map((k) => TARGET_WORDS[k].many).join(", ")}</TableCell>
      <TableCell className="align-top">{l.every_project ? "All" : "Selected"}</TableCell>
      <TableCell className="text-right align-top tabular-nums">{sayCount(l.entries ?? 0)}</TableCell>
    </TableRow>
  );
}
