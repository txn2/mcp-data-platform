import { useQuery } from "@tanstack/react-query";

import type { ServerList } from "@/api/list";
import { apiFetch } from "../portal/client";
import { one, pathOf, post, put, remove } from "./keys";

// Who can use one automation, and whose it is (#3421).

export type PrincipalKind = "persona" | "role" | "api_key" | "deleted_key";

export interface Principal {
  principal_kind: PrincipalKind;
  principal: string;
  display_name?: string;
  /** Who has the persona, or had the role when they last signed in. */
  people?: number;
  /** Of a key. Missing when it was never used. */
  last_used_at?: string;
  note?: string;
  /** Nothing has this name any more. */
  missing?: boolean;
}

export interface Grant extends Principal {
  granted_by: string;
  created_at: string;
}

export const useGrants = (id: string, enabled = true) =>
  useQuery({ queryKey: [...one(id), "grants"], queryFn: () => apiFetch<{ data: Grant[]; total: number }>(pathOf(id, "/grants")), enabled });

export const findPrincipals = (id: string, q: string, signal?: AbortSignal) =>
  apiFetch<ServerList<Principal>>(pathOf(id, `/principals?${new URLSearchParams({ ...(q && { q }), per_page: "50" })}`), { signal });

type Named = Pick<Principal, "principal_kind" | "principal">;
export const giveAccess = (id: string, principals: Named[]) => post<object>(pathOf(id, "/grants"), { principals });
export const takeAccess = (id: string, { principal_kind: kind, principal }: Named) => remove<object>(pathOf(id, `/grants/${kind}/${encodeURIComponent(principal)}`));
export const changeOwner = (id: string, owner_email: string, outputs?: "move" | "keep") => put<object>(pathOf(id, "/owner"), { owner_email, outputs });
