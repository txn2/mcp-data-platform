// The file scanner (#3032): the clamd a deployment sends files to when a
// script, a form or a message asks for a scan.
export interface FileScannerSettings {
  /** Where clamd listens, host:port; empty scans nothing. */
  address: string;
  timeout_seconds: number;
  max_bytes: number;
}

export interface FileScannerStatus extends FileScannerSettings {
  /** Whether the scanner answered when this was read. */
  status: "not_set" | "answering" | "unreachable";
  /** Why it is unreachable. */
  status_message: string;
  updated_by?: string;
  updated_at?: string;
}
