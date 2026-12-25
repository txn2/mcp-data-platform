import { BookOpen } from "lucide-react";

import { useCatalogChoices, type CatalogChoice } from "@/api/admin/hooks/connectionEditor";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { inBase } from "@/lib/inApp";
import type { PickItem } from "@/lib/picker";
import { useDebounced } from "@/lib/useDebounced";
import { plural } from "@/lib/values";
import { textOf } from "../config";
import { useEditor } from "../context";

const PAGE = "/admin/api-catalogs";

const itemOf = (c: CatalogChoice): PickItem => ({ id: c.id, name: [c.name, c.version].filter(Boolean).join(" "), detail: plural(c.operations, "operation"), group: c.fits ? "For this address" : "Others", icon: BookOpen });

/** Chooses the API catalog. Those for the same address come first. */
export function CatalogField({ label, help, required }: { label: string; help?: string; required?: boolean }) {
  const { kind, config, set } = useEditor();
  const address = useDebounced(textOf(config, kind === "graphql" ? "endpoint_url" : "base_url").trim(), 500);
  const { data, isPending, isError, refetch } = useCatalogChoices(kind, address);
  const id = textOf(config, "catalog_id");
  const items = data?.map(itemOf);
  // The catalogs open beside this page, which has things on it that are not saved.
  const link = (to: string, text: string) => <Button asChild variant="link" className="justify-self-start px-0"><a href={inBase(to)} target="_blank" rel="noreferrer">{text}<span className="sr-only">, opens in a new tab</span></a></Button>;
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1">
      <PickOneField
        label={label} help={help} required={required} missing="Choose a catalog." value={id || null} onChange={(v) => set({ catalog_id: v, ...(v ? {} : { trust_level: undefined }) })}
        known={id ? [items?.find((c) => c.id === id) ?? { id, name: id, icon: BookOpen }] : []}
        source={{ word: ["catalog", "catalogs"], placeholder: "Search catalogs", items, loading: isPending, failed: isError, onRetry: () => void refetch(), whenEmpty: "There is no catalog yet." }}
      />
      {id ? link(`${PAGE}/${encodeURIComponent(id)}`, "Open the catalog") : link(PAGE, "Create a catalog")}
    </div>
  );
}
