import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { LIST, RECONCILE, type Navigate } from "./words";

/** The two parts that administrators have. */
export function Parts({ at, onNavigate }: { at: typeof LIST | typeof RECONCILE; onNavigate: Navigate }) {
  return (
    <Tabs value={at} onValueChange={onNavigate} activationMode="manual">
      <TabsList aria-label="Parts of Scratch tables">
        <TabsTrigger value={LIST}>Tables</TabsTrigger>
        <TabsTrigger value={RECONCILE}>Reconcile</TabsTrigger>
      </TabsList>
    </Tabs>
  );
}
