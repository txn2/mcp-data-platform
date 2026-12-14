import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";
import type { FileScannerSettings, FileScannerStatus } from "../types";

// The file scanner (#3032).

const SETTINGS = ["settings", "file-scan"] as const;

export function useFileScannerSettings() {
  return useQuery({
    queryKey: SETTINGS,
    queryFn: () => apiFetch<FileScannerStatus>("/settings/file-scan"),
  });
}

export function useSetFileScanner() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (settings: FileScannerSettings) =>
      apiFetch<FileScannerStatus>("/settings/file-scan", {
        method: "PUT",
        body: JSON.stringify(settings),
      }),
    onSuccess: (data) => qc.setQueryData(SETTINGS, data),
  });
}
