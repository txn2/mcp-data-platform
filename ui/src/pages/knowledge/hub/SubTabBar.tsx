import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";

/** The parts of one tab of the Knowledge page. The number beside one is what waits there. */
export function SubTabBar<T extends string>({
  tabs,
  active,
  onSelect,
}: {
  tabs: { key: T; label: string; badge?: number }[];
  active: T;
  onSelect: (key: T) => void;
}) {
  return (
    <Tabs value={active} onValueChange={(v) => onSelect(v as T)}>
      <TabsList look="choice">
        {tabs.map((t) => (
          <TabsTrigger key={t.key} value={t.key}>
            {t.label}
            {Boolean(t.badge) && <span className="rounded-full bg-muted px-1.5 text-xs text-foreground">{t.badge}</span>}
          </TabsTrigger>
        ))}
      </TabsList>
    </Tabs>
  );
}
