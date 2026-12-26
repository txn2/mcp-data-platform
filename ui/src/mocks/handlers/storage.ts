import { http, HttpResponse } from "msw";

import type { StorageFile } from "@/api/admin/types";
import { mockStorageFiles, mockStorageHistory, mockStorageReport } from "../data/storage";
import { mockList, type MockList } from "../serverList";
import { noDatabase, problem } from "./answers";

// Where the platform stores data (#2148, #3448, internal/admin/storageapi). A
// server without a database does not measure, and has none of these.

const STORAGE = "/api/v1/admin/storage";

const FILES: MockList<StorageFile> = { text: (f) => [f.entry?.name ?? f.key], id: (f) => f.key };
const missing = () => problem(404, "There is no such address.");

export const storageHandlers = [
  http.get(STORAGE, () => (noDatabase() ? missing() : HttpResponse.json(mockStorageReport()))),

  http.get(`${STORAGE}/history`, ({ request }) => {
    const asked = new URL(request.url).searchParams;
    const store = asked.get("store");
    if (!store) return problem(400, "store must be database, seaweedfs, bucket:<name> or spool:<replica>");
    return HttpResponse.json(mockStorageHistory(store, Number(asked.get("days") ?? "30")));
  }),

  http.get(`${STORAGE}/files/list`, ({ request }) => {
    const asked = new URL(request.url).searchParams;
    const [of, bucket, purpose] = [asked.get("of"), asked.get("bucket"), asked.get("purpose")];
    if ((of !== "unused" && of !== "missing") || !bucket || !purpose) return problem(400, "of must be unused or missing, with a bucket and a purpose");
    const { counted, files } = mockStorageFiles(of, bucket, purpose);
    return mockList(request, files, FILES, { counted, counted_at: mockStorageReport().last_scan?.finished_at });
  }),
];
