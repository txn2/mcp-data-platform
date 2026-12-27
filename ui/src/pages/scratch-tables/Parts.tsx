import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { TABLE_PARTS, type Navigate } from "./words";

/** The two parts that administrators have. */
export function Parts({ at, onNavigate }: { at: (typeof TABLE_PARTS)[number]["path"]; onNavigate: Navigate }) {
  return (
    <Tabs value={at} onValueChange={onNavigate} activationMode="manual">
      <TabsList aria-label="Parts of Scratch tables">
        {TABLE_PARTS.map((p) => <TabsTrigger key={p.path} value={p.path}>{p.label}</TabsTrigger>)}
      </TabsList>
    </Tabs>
  );
}
