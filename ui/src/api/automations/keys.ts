import type { QueryClient } from "@tanstack/react-query";

import { apiFetch } from "../portal/client";

/** Everything the server says about automations is kept under this. */
export const AUTOMATIONS = ["automations"] as const;
export const LIST = [...AUTOMATIONS, "list"] as const;
export const SCHEDULES = [...AUTOMATIONS, "schedules"] as const;
export const RUNS = [...AUTOMATIONS, "runs"] as const;
export const HANDLERS = [...AUTOMATIONS, "handlers"] as const;
export const ENDPOINTS = [...AUTOMATIONS, "endpoints"] as const;

/** Everything on the page of one automation. */
export const one = (id: string) => [...AUTOMATIONS, "one", id] as const;

export const pathOf = (id: string, rest = "") => `/scripts/${encodeURIComponent(id)}${rest}`;

export const post = <T>(path: string, body?: object, headers?: Record<string, string>) =>
  apiFetch<T>(path, { method: "POST", body: body && JSON.stringify(body), headers });
export const put = <T>(path: string, body: object, headers?: Record<string, string>) =>
  apiFetch<T>(path, { method: "PUT", body: JSON.stringify(body), headers });
export const remove = <T>(path: string, headers?: Record<string, string>) => apiFetch<T>(path, { method: "DELETE", headers });

export const again = (qc: QueryClient, ...keys: (readonly unknown[])[]) => Promise.all(keys.map((queryKey) => qc.invalidateQueries({ queryKey })));
