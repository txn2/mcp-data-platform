import { useSharePersonas } from "@/api/portal/hooks";

/** The names people know the personas by. */
export function usePersonaNames(): (name: string) => string {
  const { data } = useSharePersonas();
  return (name) => data?.personas.find((p) => p.name === name)?.display_name || name;
}
