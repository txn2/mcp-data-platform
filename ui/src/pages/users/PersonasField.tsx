import { IdCard } from "lucide-react";

import { usePersonas } from "@/api/admin/hooks";
import { PickManyField } from "@/components/ui/picker";
import type { PickItem, PickSource } from "@/lib/picker";

/** The personas that can be added by hand. An external one is only given by a role. */
function useSource(has: string[]): PickSource {
  const { data, isError, refetch } = usePersonas();
  const reason = (name: string, external?: boolean) => {
    if (external) return "Only a role can give it";
    return has.includes(name) ? "It was added already" : undefined;
  };
  return {
    word: ["persona", "personas"],
    placeholder: "Search personas",
    items: data?.personas.map((p) => ({ id: p.name, name: p.display_name, words: p.name, detail: p.description, icon: IdCard, reason: reason(p.name, p.external) })),
    loading: !data && !isError,
    failed: isError,
    onRetry: () => void refetch(),
  };
}

export function PersonasField({ value, onChange, help, required, has = [], children }: { value: string[]; onChange: (value: string[], items: PickItem[]) => void; help: string; required?: boolean; /** Those that were added already. */ has?: string[]; children?: React.ReactNode }) {
  const source = useSource(has);
  return (
    <>
      <PickManyField label="Personas" required={required} missing="Choose at least one persona." source={source} help={help} value={value} onChange={onChange} />
      {children}
    </>
  );
}
