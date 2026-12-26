import { useSettingSection, type SectionView } from "@/api/admin/hooks/settingSections";
import type { SettingsSectionProps } from "@/components/ui/settings-section";

/** A section whose entries are saved one by one, or that only shows something: channels, attributes, references. */
export function useListSection<S extends object, F = object>(id: string, again?: (view: SectionView<S, F> | undefined) => number | false) {
  const query = useSettingSection<S, F>(id, again);
  const view = query.data;
  const section: Omit<SettingsSectionProps, "title" | "children"> = {
    still: view?.can_save === false ? (view.why_not ?? "This cannot be changed here.") : undefined,
    load: view ? undefined : query.isError ? "failed" : "loading",
    onAgain: () => void query.refetch(),
  };
  return { form: view?.settings, view, facts: view?.facts ?? undefined, factsFailed: view?.facts_failed === true, still: section.still !== undefined, versionOf: (entry: string) => view?.versions?.[entry]?.version, section };
}
