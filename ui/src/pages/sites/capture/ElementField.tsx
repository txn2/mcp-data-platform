import { Heading, Image, Link, MousePointerClick, TextCursorInput, type LucideIcon } from "lucide-react";

import { usePageElements, type PagePlace } from "@/api/sites/captures";
import { PickOneField } from "@/components/ui/picker";
import type { CaptureForm } from "./captureForm";

const KINDS: Record<PagePlace["kind"], [string, LucideIcon]> = { button: ["Button", MousePointerClick], link: ["Link", Link], field: ["Field", TextCursorInput], heading: ["Heading", Heading], picture: ["Picture", Image] };
export const kindWord = (kind: PagePlace["kind"]) => KINDS[kind][0].toLowerCase();

/** The screen its elements are read on. */
export const screenAsk = (f: Pick<CaptureForm, "path" | "screen" | "width">) => ({ path: f.path, ...(f.screen === "width" ? { width: f.width ?? undefined } : { size: f.screen === "all" ? "phone" : f.screen }) });

/** An element of the page, by the words that are on it. A CSS selector can be typed. */
export function ElementField({ label, site, environment, form, value, onChange }: { label: string; site: string; environment: string; form: CaptureForm; value: string; onChange: (selector: string) => void }) {
  const { data, isLoading, isError, refetch } = usePageElements(site, environment, screenAsk(form), form.path !== "");
  const items = (data?.elements ?? []).map((e) => ({ id: e.selector, name: e.name || e.selector, detail: `${KINDS[e.kind][0]}. ${e.selector}`, icon: KINDS[e.kind][1], group: "On this page" }));
  const known = value && !items.some((i) => i.id === value) ? [{ id: value, name: value }] : [];
  return (
    <PickOneField
      label={label} required missing="Choose an element of the page." value={value || null} known={known} onChange={(id) => onChange(id ?? "")}
      source={{ word: ["element", "elements"], placeholder: "Search buttons, links and fields", items, total: data?.total, loading: isLoading, failed: isError, onRetry: () => void refetch(), accept: (text) => { const t = text.trim(); return t && t.length <= 500 && /^[#.a-z[*]/i.test(t) ? { id: t, name: t, detail: "Use this CSS selector" } : null; } }}
    />
  );
}
