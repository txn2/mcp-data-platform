import * as React from "react";
import { ChevronRight, Plug } from "lucide-react";

import { useApiActivity, type ApiConnection } from "@/api/admin/hooks/dashboard";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { inBase } from "@/lib/inApp";
import { plural } from "@/lib/values";
import { openHere } from "@/components/ui/list-name";
import { apiPath } from "../address";

type Go = (path: string) => void;

function Choose({ at, onClose, onNavigate }: { at: string; onClose: () => void; onNavigate: Go }) {
  const { data, isPending, isError, refetch } = useApiActivity(at);
  const [name, setName] = React.useState<string | null>(null);
  const items = (data?.connections ?? []).map((c) => ({ id: c.name, name: c.name, icon: Plug, detail: c.gone ? "Deleted" : c.requests > 0 ? plural(c.requests, "request") : "No requests in this period" }));
  const show = () => {
    if (!name) return;
    onClose();
    onNavigate(apiPath(at, name));
  };
  return (
    <Sheet open kind="small" dirty={false} title="Choose a connection" onClose={onClose} onSubmit={show} footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">Show</Button></>}>
      <PickOneField
        label="Connection" help="Includes connections without requests in this period." required missing="Choose a connection."
        value={name} onChange={setName}
        source={{ word: ["connection", "connections"], placeholder: "Search connections", items, loading: isPending, failed: isError, onRetry: () => void refetch() }}
      />
    </Sheet>
  );
}

function levels(at: string, connection?: string, endpoint?: string) {
  const up = [{ name: "All connections", path: apiPath(at) }];
  if (connection) up.push({ name: connection, path: apiPath(at, connection) });
  if (endpoint) up.push({ name: endpoint, path: "" });
  return up;
}

/** The connection's own page. One that was deleted, or whose kind is not known, has none. */
const pageOf = (of?: ApiConnection) => of?.kind && !of.gone && `/admin/connections/${encodeURIComponent(of.kind)}/${encodeURIComponent(of.name)}`;

/** The level that is shown, the way back up, and the way to the connection and its calls. */
export function Trail({ at, connection, endpoint, says, of, onNavigate }: {
  at: string;
  connection?: string;
  /** What the endpoint is called. */
  endpoint?: string;
  /** What finds the endpoint's calls. */
  says?: string;
  of?: ApiConnection;
  onNavigate: Go;
}) {
  const [choosing, setChoosing] = React.useState(false);
  const here = React.useRef<HTMLElement>(null);
  const level = `${connection ?? ""}/${endpoint ?? ""}`;
  const was = React.useRef(level);
  React.useEffect(() => {
    if (was.current !== level) here.current?.focus();
    was.current = level;
  }, [level]);
  const up = levels(at, connection, endpoint);
  const page = pageOf(of);
  const calls = () => {
    const q = new URLSearchParams({ "f.connection": connection!, "f.at": at });
    if (says) q.set("q", says);
    onNavigate(`/admin/calls?${q}`);
  };
  return (
    <div className="flex flex-wrap items-center gap-2">
      <nav aria-label="Breadcrumbs" className="min-w-0 flex-1 basis-60">
        <ol className="flex flex-wrap items-center gap-x-1">
          {up.map(({ name, path }, i) => (
            <li key={path} className="inline-flex min-w-0 items-center gap-1">
              {i > 0 && <ChevronRight aria-hidden className="size-3.5 shrink-0 text-muted-foreground" />}
              {i === up.length - 1
                ? <b ref={here} tabIndex={-1} aria-current="page" className="font-semibold wrap-anywhere outline-none">{name}</b>
                : <Button asChild variant="link" className="h-auto min-h-control px-0 text-left whitespace-normal wrap-anywhere"><a href={inBase(path)} onClick={openHere(() => onNavigate(path))}>{name}</a></Button>}
            </li>
          ))}
        </ol>
      </nav>
      <Button type="button" variant="outline" onClick={() => setChoosing(true)}>{connection ? "Choose another connection…" : "Choose a connection…"}</Button>
      {connection && <Button type="button" variant="outline" onClick={calls}>View calls</Button>}
      {page && !endpoint && <Button type="button" variant="outline" onClick={() => onNavigate(page)}>Open connection</Button>}
      {choosing && <Choose at={at} onClose={() => setChoosing(false)} onNavigate={onNavigate} />}
    </div>
  );
}
