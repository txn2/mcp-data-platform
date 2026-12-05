import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch, apiFetchRaw } from "../client";
import { apiFetch as portalFetch } from "@/api/portal/client";
import type {
  AddressCheck,
  RoleCheck,
  AccessReport,
  Account,
  AddPersonInput,
  AddressSeen,
  CombineMode,
  CombinePreview,
  PeopleFilter,
  PeopleList,
  PersonDetail,
  PersonaPeople,
  PersonasSettings,
} from "../types";

// People (#2269, #2882, #2883).

const KEY = ["people"] as const;

/**
 * PeopleRefusal is a change the platform refused: the rule's code, its
 * sentence, and for an address what the platform found.
 */
export class PeopleRefusal extends Error {
  constructor(
    public status: number,
    public code: string,
    detail: string,
    public seen?: AddressSeen,
  ) {
    super(detail);
    this.name = "PeopleRefusal";
  }
}

async function change<T>(path: string, method: string, body?: unknown): Promise<T> {
  const res = await apiFetchRaw(path, {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const json = (await res.json().catch(() => ({}))) as Record<string, unknown>;
  if (!res.ok) {
    throw new PeopleRefusal(
      res.status,
      typeof json.code === "string" ? json.code : "",
      typeof json.detail === "string" && json.detail
        ? json.detail
        : `The change failed with status ${res.status}`,
      json.seen as AddressSeen | undefined,
    );
  }
  return json as T;
}

const person = (email: string) => `/people/${encodeURIComponent(email)}`;

export function usePeople(filter: PeopleFilter, q: string) {
  const params = new URLSearchParams({ filter, limit: "500" });
  if (q) params.set("q", q);
  return useQuery({
    queryKey: [...KEY, "list", filter, q],
    queryFn: () => apiFetch<PeopleList>(`/people?${params.toString()}`),
  });
}

export function usePerson(email: string) {
  return useQuery({
    queryKey: [...KEY, "person", email],
    queryFn: () => apiFetch<PersonDetail>(person(email)),
    enabled: !!email,
  });
}

export function usePersonAccess(email: string, enabled: boolean) {
  return useQuery({
    queryKey: [...KEY, "access", email],
    queryFn: () => apiFetch<AccessReport>(`${person(email)}/access`),
    enabled: enabled && !!email,
  });
}

export function usePersonaPeople(name: string) {
  return useQuery({
    queryKey: [...KEY, "persona", name],
    queryFn: () =>
      apiFetch<PersonaPeople>(`/personas/${encodeURIComponent(name)}/people`),
    enabled: !!name,
  });
}

function usePeopleChange<V>(fn: (v: V) => Promise<PersonDetail>) {
  const qc = useQueryClient();
  return useMutation<PersonDetail, PeopleRefusal, V>({
    mutationFn: fn,
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: KEY });
      void qc.invalidateQueries({ queryKey: ["users"] });
    },
  });
}

export const useAddPerson = () =>
  usePeopleChange((in_: AddPersonInput) => change("/people", "POST", in_));

export const useAssignPersonas = () =>
  usePeopleChange(({ email, personas }: { email: string; personas: string[] }) =>
    change(`${person(email)}/personas`, "PUT", { personas }),
  );

export const useReturnToIdentityProvider = () =>
  usePeopleChange((email: string) => change(`${person(email)}/personas`, "DELETE"));

export const useSetNoAccess = () =>
  usePeopleChange(({ email, on }: { email: string; on: boolean }) =>
    change(`${person(email)}/no-access`, on ? "PUT" : "DELETE"),
  );

export const useAddAddress = () =>
  usePeopleChange(({ email, address }: { email: string; address: string }) =>
    change(`${person(email)}/addresses`, "POST", { address }),
  );

/** useAddressCheck is what adding address to the person would move, or the refusal it would meet (#2894). */
export function useAddressCheck(email: string, address: string) {
  return useQuery({
    queryKey: [...KEY, "address-check", email, address],
    queryFn: () => apiFetch<AddressCheck>(`${person(email)}/addresses/check?address=${encodeURIComponent(address)}`),
    enabled: address !== "",
    staleTime: 0,
  });
}

export const useAddRole = () =>
  usePeopleChange(({ email, role }: { email: string; role: string }) => change(`${person(email)}/roles`, "POST", { role }));

export const useRemoveRole = () =>
  usePeopleChange(({ email, role }: { email: string; role: string }) =>
    change(`${person(email)}/roles/${encodeURIComponent(role)}`, "DELETE"),
  );

/** useRoleCheck is what assigning role to the person would change, or the refusal it would meet (#2902). */
export function useRoleCheck(email: string, role: string) {
  return useQuery({
    queryKey: [...KEY, "role-check", email, role],
    queryFn: () => apiFetch<RoleCheck>(`${person(email)}/roles/check?role=${encodeURIComponent(role)}`),
    enabled: role !== "",
    staleTime: 0,
  });
}

export const useRemoveAddress = () =>
  usePeopleChange(({ email, address }: { email: string; address: string }) =>
    change(`${person(email)}/addresses/${encodeURIComponent(address)}`, "DELETE"),
  );

export const useMakePrimary = () =>
  usePeopleChange(({ email, address }: { email: string; address: string }) =>
    change(`${person(email)}/primary`, "PUT", { address }),
  );

export function usePersonasSettings() {
  return useQuery({
    queryKey: [...KEY, "settings"],
    queryFn: () => apiFetch<PersonasSettings>("/settings/personas"),
  });
}

export function useCombinePreview(combine: CombineMode, enabled: boolean) {
  return useQuery({
    queryKey: [...KEY, "preview", combine],
    queryFn: () =>
      apiFetch<CombinePreview>(`/settings/personas/preview?combine=${combine}`),
    enabled,
  });
}

export function usePutPersonasSettings() {
  const qc = useQueryClient();
  return useMutation<PersonasSettings, PeopleRefusal, CombineMode>({
    mutationFn: (combine) => change("/settings/personas", "PUT", { combine }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: KEY });
    },
  });
}

// The caller's own account (#2883).

const ACCOUNT = ["me", "account"] as const;

export function useAccount() {
  return useQuery({
    queryKey: ACCOUNT,
    queryFn: () => portalFetch<Account>("/me/account"),
  });
}

export function useChooseNotifyTo() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (address: string) =>
      portalFetch<Account>("/me/notify-to", {
        method: "PUT",
        body: JSON.stringify({ address }),
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ACCOUNT });
    },
  });
}
