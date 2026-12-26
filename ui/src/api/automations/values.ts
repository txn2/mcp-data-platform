import { useQuery } from "@tanstack/react-query";

import { apiFetch } from "../portal/client";
import { one, pathOf } from "./keys";

// What a person can choose from when an automation asks for values (#3407).

/** The last values that the reader gave to each question. */
export const useUsedValues = (id: string) => useQuery({ queryKey: [...one(id), "used-values"], queryFn: () => apiFetch<{ values?: Record<string, unknown[]> }>(pathOf(id, "/used-values")), staleTime: 60_000 });

export interface ConnectionChoice {
  name: string;
  kind?: string;
  description?: string;
}
export const useConnectionChoices = (id: string) => useQuery({ queryKey: [...one(id), "connections"], queryFn: () => apiFetch<{ data?: ConnectionChoice[]; note?: string }>(pathOf(id, "/connections")), staleTime: 60_000 });
