/** readFailed reports a read that failed with nothing read before to show (#3545). */
export function readFailed(q: { isError: boolean; data?: unknown }): boolean {
  return q.isError && q.data === undefined;
}
