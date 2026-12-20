import { http, HttpResponse } from "msw";
import type { FileScannerSettings, FileScannerStatus } from "@/api/admin/types";

// Admin > Settings > File scanner (#3032). An address holding "down" does not
// answer.

const PATH = "/api/v1/admin/settings/file-scan";

let settings: FileScannerSettings = { address: "clamd:3310", timeout_seconds: 15, max_bytes: 25 << 20 };
let saved: Pick<FileScannerStatus, "updated_by" | "updated_at"> = {};

function answer(): FileScannerStatus {
  if (!settings.address) return { ...settings, ...saved, status: "not_set", status_message: "" };
  if (settings.address.includes("down")) {
    return { ...settings, ...saved, status: "unreachable", status_message: `connecting: dial tcp: lookup ${settings.address}: no such host` };
  }
  return { ...settings, ...saved, status: "answering", status_message: "" };
}

export const fileScannerHandlers = [
  http.get(PATH, () => HttpResponse.json(answer())),
  http.put(PATH, async ({ request }) => {
    const body = (await request.json()) as FileScannerSettings;
    if (body.address && !/^[^\s/@]+:\d+$/.test(body.address)) {
      return HttpResponse.json(
        { detail: "invalid file scan settings: the address is a host and a port, such as clamd:3310" },
        { status: 400 },
      );
    }
    if (body.max_bytes < 1 || body.max_bytes > 2 * 2 ** 30) {
      return HttpResponse.json(
        { detail: "invalid file scan settings: the largest file is from 1 to 2147483648 bytes" },
        { status: 400 },
      );
    }
    settings = body;
    saved = { updated_by: "sarah.chen@example.com", updated_at: new Date().toISOString() };
    return HttpResponse.json(answer());
  }),
];
