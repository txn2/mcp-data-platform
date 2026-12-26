import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn } from "@/api/changes";
import { apiFetch } from "../client";

// The sections of Settings (#3502): each is read with where its values come
// from, who saved it last and what is true now beside it, and is saved by its
// own route with the version it was read with.

export interface SectionSaved {
  id: string;
  name: string;
  /** Goes with a save. "0" for a section nobody has saved. */
  version: string;
  changed_by?: string;
  changed_at?: string;
  can_save: boolean;
  why_not?: string;
}

export interface ListedSection extends SectionSaved {
  /** What is wrong there now. */
  attention?: string;
}

export type ValueSource = "settings" | "config" | "default";

export interface EntryVersion {
  key: string;
  version: string;
  changed_by?: string;
  changed_at?: string;
}

export interface SectionView<S = object, F = object> extends ListedSection {
  settings: S;
  sources: Record<string, ValueSource>;
  /** What applies to each value while nothing is saved here. */
  usual: Record<string, { value: unknown; source: "config" | "default" }>;
  /** A section that is a list has a version for each entry. */
  versions?: Record<string, EntryVersion>;
  /** Who an alert tells besides its recipients. */
  also_told?: string;
  facts?: F | null;
  facts_failed?: boolean;
}

const SECTIONS = ["settings", "sections"] as const;
export const sectionKey = (id: string) => [...SECTIONS, "one", id] as const;
const LIST = [...SECTIONS, "list"] as const;

export const readSection = <S, F>(id: string) => apiFetch<SectionView<S, F>>(`/settings/sections/${encodeURIComponent(id)}`);

export const useSettingSections = () => useQuery({ queryKey: LIST, queryFn: () => apiFetch<{ sections: ListedSection[]; need_attention: number }>("/settings/sections") });

export const useSettingSection = <S, F>(id: string, again?: (view: SectionView<S, F> | undefined) => number | false) =>
  useQuery<SectionView<S, F>>({ queryKey: sectionKey(id), queryFn: () => readSection<S, F>(id), refetchInterval: again && ((q) => again(q.state.data)) });

/** Saves something of a section by its own route. `version` is left out where nothing can be overwritten. */
export const saveSetting = <T = unknown>(path: string, body: unknown, version?: string, method = "PUT") =>
  apiFetch<T>(path, { method, headers: basedOn(version), body: body === undefined ? undefined : JSON.stringify(body) });

/** Reads again what a save may have changed: the section, and what the list says of it. */
export function useReread(id: string) {
  const qc = useQueryClient();
  return () => Promise.all([qc.invalidateQueries({ queryKey: sectionKey(id) }), qc.invalidateQueries({ queryKey: LIST })]);
}

/** Pages elsewhere that show what a section sets, by the first part of what they read. */
const SHOWN_ELSEWHERE: Record<string, readonly unknown[][]> = {
  "application-databases": [["appdb"], ["appdb-health-settings"]],
  "file-scanner": [["system", "info"]],
  personas: [["people"], ["users"]],
  "platform-feedback": [["platform-feedback"], ["settings", "platform-feedback"]],
  resources: [["resources"], ["portal", "upload-limit"]],
  sites: [["sites"], ["admin", "sites"]],
  storage: [["storage"]],
  webhooks: [["webhook-sources"]],
};

/** Tells everything else that shows a section's values, without waiting for it. */
export function useTellOthers(id: string) {
  const qc = useQueryClient();
  return () => {
    void qc.invalidateQueries({ queryKey: LIST });
    SHOWN_ELSEWHERE[id]?.forEach((queryKey) => void qc.invalidateQueries({ queryKey }));
  };
}

// --- Who is told (#3503) ---

/** Who one alert is sent to: addresses, personas (whoever has them then) and channels. */
export interface Recipients {
  people: string[];
  personas: string[];
  channels: string[];
}

export interface ToldPerson {
  email: string;
  /** Chosen by name, and not only through a persona. */
  named: boolean;
  personas: string[];
}

/** Who the recipients come to now, and what is wrong with any of them. */
export interface RecipientsView {
  told: ToldPerson[];
  channels: number;
  persona_options: { name: string; display_name: string; people: number }[];
  unknown_personas: string[];
  empty_personas: string[];
  unknown_channels: string[];
  disabled_channels: string[];
  disconnected_channels: string[];
  /** They were set to have no access, and are told nothing. */
  left: string[];
  no_account: string[];
}

export const useResolvedRecipients = (to: Recipients) =>
  useQuery({
    queryKey: ["settings", "alert-recipients", to],
    queryFn: () => saveSetting<RecipientsView>("/settings/alert-recipients/resolve", to, undefined, "POST"),
    placeholderData: keepPreviousData,
  });

export interface AlertTest {
  people: ToldPerson[];
  channels: { name: string; sent: boolean; reason?: string }[];
  channels_sent: number;
}

/** Sends the section's alert to everybody who is saved, marked as a test. */
export const useAlertTest = (id: string) => useMutation({ mutationFn: () => apiFetch<AlertTest>(`/settings/sections/${id}/test`, { method: "POST" }) });
