// Asking again changes none of these: signed out, not allowed, not there.
const FINAL = [401, 403, 404, 410];

/** Whether a read that failed is asked once more. A clear answer is not. */
export function retryRead(failures: number, error: unknown): boolean {
  const status = (error as { status?: unknown } | null)?.status;
  return failures < 1 && !(typeof status === "number" && FINAL.includes(status));
}
