import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useIsMobile } from "@/hooks/useIsMobile";
import { useAuthStore } from "@/stores/auth";
import { baseOf, ENDPOINTS_PAGE, HANDLERS_PAGE } from "../routes";
import type { Navigate } from "../words";

export type SectionPart = "list" | "schedules" | "runs" | "endpoints" | "handlers";

/** The lists of the section. The last two are for administrators. */
export function SectionTabs({ at, currentPath, onNavigate }: { at: SectionPart; currentPath: string; onNavigate: Navigate }) {
  const admin = useAuthStore((s) => s.isAdmin());
  const phone = useIsMobile();
  const base = baseOf(currentPath);
  const all: { id: SectionPart; label: string; to: string }[] = [
    { id: "list", label: "Automations", to: base },
    { id: "schedules", label: "Schedules", to: `${base}/schedules` },
    { id: "runs", label: "Runs", to: `${base}/runs` },
    ...(admin ? [{ id: "endpoints" as const, label: "Endpoints", to: ENDPOINTS_PAGE }, { id: "handlers" as const, label: "Handlers", to: HANDLERS_PAGE }] : []),
  ];
  const go = (id: string) => onNavigate(all.find((t) => t.id === id)!.to);
  if (phone) {
    return (
      <Select value={at} onValueChange={go}>
        <SelectTrigger aria-label="Part of Automations" className="w-full"><SelectValue /></SelectTrigger>
        <SelectContent>{all.map((t) => <SelectItem key={t.id} value={t.id}>{t.label}</SelectItem>)}</SelectContent>
      </Select>
    );
  }
  return (
    <Tabs value={at} onValueChange={go} activationMode="manual">
      <TabsList aria-label="Parts of Automations">{all.map((t) => <TabsTrigger key={t.id} value={t.id}>{t.label}</TabsTrigger>)}</TabsList>
    </Tabs>
  );
}
