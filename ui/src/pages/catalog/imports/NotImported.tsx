import { useState } from "react";
import { Copy } from "lucide-react";

import { useSkipped, type DataHubImport, type ImportReport, type SkipCode, type SkippedItem } from "@/api/admin/hooks/catalogImports";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button, IconButton } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { Loading, NotLoaded } from "@/components/ui/say";
import { ItemLink } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { useDebounced } from "@/lib/useDebounced";
import { sayCount, sayNumber } from "@/lib/values";
import { ShowMore } from "@/pages/knowledge/parts/CardParts";
import { tabPath } from "../address";
import type { Navigate } from "../CatalogTabs";
import { kindOf, placeOf, reasonsOf, WHY } from "./words";

function Reasons({ reasons, chosen, onChoose }: { reasons: [SkipCode, number][]; chosen: SkipCode | null; onChoose: (code: SkipCode | null) => void }) {
  return (
    <ul aria-label="Reasons" className="grid gap-2">
      {reasons.map(([code, n]) => (
        <li key={code}>
          <Button type="button" variant="outline" wrap aria-pressed={chosen === code} onClick={() => onChoose(chosen === code ? null : code)} className="h-auto w-full items-start justify-between gap-3 px-3 py-2 text-left aria-pressed:border-primary aria-pressed:bg-selected">
            <span className="min-w-0"><b className="block">{WHY[code]?.what ?? "Another reason"}</b>{WHY[code]?.help && <span className="block font-normal text-muted-foreground">{WHY[code].help}</span>}</span>
            <span className="shrink-0 font-normal tabular-nums">{sayNumber(n)}</span>
          </Button>
        </li>
      ))}
    </ul>
  );
}

function Where({ place, onNavigate }: { place: NonNullable<SkippedItem["place"]>; onNavigate: Navigate }) {
  const { word, path } = placeOf(place);
  const name = place.name || "one without a name";
  return <>. Found in the {word} {path ? <ItemLink name={name} href={inBase(path)} onOpen={() => onNavigate(path)} /> : <bdi>{name}</bdi>}</>;
}

function Item({ item, onNavigate }: { item: SkippedItem; onNavigate: Navigate }) {
  return (
    <li className="flex items-start gap-2 border-b py-2 last:border-b-0">
      <span className="min-w-0 flex-1 wrap-anywhere">
        <span className="mr-2.5 font-mono text-code font-semibold">{item.name || item.urn}</span><span className="text-muted-foreground">{kindOf(item)}</span>
        <span className="block text-muted-foreground">{WHY[item.code]?.what ?? item.reason}{item.place && <Where place={item.place} onNavigate={onNavigate} />}</span>
      </span>
      <IconButton label={`Copy the DataHub name of ${item.name || item.urn}`} onClick={() => copyText(item.urn, "The DataHub name")}><Copy aria-hidden /></IconButton>
    </li>
  );
}

type Found = ReturnType<typeof useSkipped>;

function Items({ found: { data, isError, refetch, fetchNextPage }, onClear, onNavigate }: { found: Found; onClear: () => void; onNavigate: Navigate }) {
  if (!data) return isError ? <NotLoaded small what="The list" onRetry={() => void refetch()} /> : <Loading label="Loading what was not imported" />;
  const items = data.pages.flatMap((p) => p.items);
  if (items.length === 0) return <p>Nothing matches. <Button type="button" variant="link" className="px-0" onClick={onClear}>Show everything</Button></p>;
  return (
    <>
      <ul aria-label="What was not imported" className="border-t">{items.map((item) => <Item key={item.position} item={item} onNavigate={onNavigate} />)}</ul>
      <ShowMore shown={items.length} total={data.pages[0]!.total} onShow={() => void fetchNextPage()} />
    </>
  );
}

/** What an import left out: how much for which reason, and each thing by name. */
export function NotImported({ of, onNavigate }: { of: DataHubImport & { report: ImportReport }; onNavigate: Navigate }) {
  const [code, setCode] = useState<SkipCode | null>(null);
  const [typed, setTyped] = useState("");
  const found = useSkipped(of.id, useDebounced(typed, 250), code);
  const reasons = reasonsOf(of.report);
  const scans = tabPath("scans");
  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <h3 className="font-semibold">What was not imported <span className="font-normal text-muted-foreground">{sayCount(of.not_imported)}</span></h3>
      <Reasons reasons={reasons} chosen={code} onChoose={setCode} />
      {reasons.some(([c]) => c === "not_cataloged") && <div><Button asChild variant="outline"><a href={inBase(scans)} onClick={openHere(() => onNavigate(scans))}>Open Scans</a></Button></div>}
      <div className="flex flex-wrap items-center gap-2">
        <SearchInput type="search" aria-label="Search what was not imported" placeholder="Search what was not imported" value={typed} onChange={(e) => setTyped(e.target.value)} />
        {code && <Button type="button" variant="link" onClick={() => setCode(null)}>Show all reasons</Button>}
      </div>
      <Items found={found} onClear={() => { setCode(null); setTyped(""); }} onNavigate={onNavigate} />
    </section>
  );
}
