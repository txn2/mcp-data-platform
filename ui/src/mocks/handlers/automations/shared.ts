import { HttpResponse } from "msw";

export const PORTAL = "/api/v1/portal";
export const ADMIN = "/api/v1/admin";

export const problem = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", title: detail, status, detail, ...more }, { status });
export const gone = () => problem(404, "This automation does not exist, or you cannot open it.");
export const REFUSED = "only the owner or an administrator can do this";

/** One action on several, each allowed or refused by itself. */
export function eachOf(action: string, ids: string[], act: (id: string) => string | undefined) {
  const skipped: { id: string; reason: string }[] = [];
  const applied = ids.filter((id) => {
    const reason = act(id);
    if (reason) skipped.push({ id, reason });
    return !reason;
  });
  return HttpResponse.json({ action, requested: ids.length, applied, skipped });
}

/** A save that would give other results: the person says what is different, and agrees. */
export const differs = () =>
  problem(409, "this version changes what the automation does, so it was not saved", {
    type: "urn:mcp-data-platform:problem:behavior_change",
    differences: [
      { run: "dpx_1", kind: "result", subject: "platform.result", detail: 'returns {"stores": 6} from platform.result, where the saved version returned {"stores": 5}' },
      { run: "dpx_1", kind: "write", subject: "weekly-sales.csv", detail: "writes 6 rows to weekly-sales.csv, where the saved version wrote 5" },
    ],
  });
