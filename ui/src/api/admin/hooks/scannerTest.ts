import { useMutation } from "@tanstack/react-query";

import { saveSetting } from "./settingSections";

export interface ScannerAnswer {
  answers: boolean;
  /** Why it does not, in a sentence. */
  reason?: string;
}

/** Asks a scanner at an address that may not be saved yet whether it answers (#3524). */
export const useScannerTest = () =>
  useMutation({ mutationFn: ({ address, seconds }: { address: string; seconds: number }) => saveSetting<ScannerAnswer>("/settings/file-scan/test", { address, timeout_seconds: seconds }, undefined, "POST") });
