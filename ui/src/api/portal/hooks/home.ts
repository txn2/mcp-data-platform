import { useQuery } from "@tanstack/react-query";

import type { Placed } from "@/pages/home/widgets/contract";
import { apiFetch } from "../client";

/** How the signed-in person arranged Home (#3650). Widgets is null for one who changed nothing, which the server says with version 0. */
export interface HomeArrangement {
  version: number;
  widgets: Placed[] | null;
}

export const homeKey = ["home-arrangement"] as const;

async function read(): Promise<HomeArrangement> {
  const { version, widgets } = await apiFetch<{ version: number; widgets: Placed[] }>("/me/home");
  return { version, widgets: version === 0 ? null : widgets };
}

export const useHomeArrangement = () => useQuery({ queryKey: homeKey, queryFn: read });

export const saveHome = (version: number, widgets: Placed[]) => apiFetch<HomeArrangement>("/me/home", { method: "PUT", body: JSON.stringify({ version, widgets }) });

/** Goes back to the default of the installed release: nothing stays stored. */
export const resetHome = (version: number) => apiFetch<HomeArrangement>(`/me/home?version=${version}`, { method: "DELETE" });
