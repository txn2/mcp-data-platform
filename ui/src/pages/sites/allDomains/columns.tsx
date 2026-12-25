import { Globe, Lock, Plug } from "lucide-react";

import type { AnyDomain } from "@/api/sites/domains";
import type { ListColumn } from "@/components/ui/list";
import { When } from "@/components/ui/values";
import { sayWhen } from "@/lib/values";
import { DomainStatus } from "../domains/DomainStatus";
import { sayDay, sayDomain } from "../domains/domainWords";
import { Quiet } from "../parts";
import { OPEN_WORDS, sayRole, sayServes } from "./words";

const ICONS = { anyone: Globe, sign_in: Lock, endpoints: Plug };

const OpenTo = ({ d }: { d: AnyDomain }) => {
  const Icon = ICONS[d.access];
  return <span className="inline-flex items-center gap-1.25 align-middle"><Icon aria-hidden className="size-3.5 shrink-0" />{OPEN_WORDS[d.access]}</span>;
};
const Serves = ({ d }: { d: AnyDomain }) => <span className="block min-w-0"><span className="block truncate" title={sayServes(d)}>{sayServes(d)}</span><Quiet className="block truncate text-xs">{sayRole(d)}</Quiet></span>;
const sayUntil = (d: AnyDomain) => (d.state?.kind === "expired" ? "Expired" : sayDay(d.state?.certificate_until) || "None");

const COLUMNS: Record<"status" | "opens" | "access" | "certificate", ListColumn<AnyDomain>> = {
  status: { id: "status", label: "Status", text: (d) => (d.state ? sayDomain(d.state).short : ""), cell: (d) => d.state && <DomainStatus state={d.state} short />, width: 225, order: "amount" },
  opens: { id: "opens", label: "Opens", text: sayServes, cell: (d) => <Serves d={d} />, width: 220, order: "text" },
  access: { id: "access", label: "Who can open it", text: (d) => OPEN_WORDS[d.access], cell: (d) => <OpenTo d={d} />, width: 180, order: "text" },
  certificate: { id: "certificate", label: "Certificate until", text: sayUntil, cell: (d) => (d.state?.works ? sayUntil(d) : <Quiet>{sayUntil(d)}</Quiet>), width: 150, order: "time" },
};
export const columns = (addresses: boolean, nameOf: (email: string) => string): ListColumn<AnyDomain>[] => [
  ...(addresses ? [COLUMNS.opens] : [COLUMNS.status, COLUMNS.opens, COLUMNS.access, COLUMNS.certificate]),
  { id: "added_by", label: "Added by", text: (d) => nameOf(d.added_by ?? ""), width: 140, order: "text" },
  { id: "added", label: "Added", text: (d) => (d.added_at ? sayWhen(new Date(d.added_at)) : ""), cell: (d) => d.added_at && <When at={d.added_at} />, width: 112, order: "time" },
];
