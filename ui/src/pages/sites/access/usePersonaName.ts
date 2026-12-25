import { useSharePersonas } from "@/api/portal/hooks";

/** The name of a persona, which a person may only know by its short one. */
export function usePersonaName(): (id: string) => string {
  const personas = useSharePersonas().data?.personas ?? [];
  return (id) => personas.find((p) => p.name === id)?.display_name || id;
}
