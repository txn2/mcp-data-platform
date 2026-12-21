import { useState, useCallback } from "react";
import { useTestConnectionInstance } from "@/api/admin/hooks";
import type { ConnectionTestResult } from "@/api/admin/types";
import { isNotTested, NotTested } from "@/components/secrets/WaitingFor";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Plug } from "lucide-react";

// ConnectionTestButton opens a stored connection and reports what its upstream
// said.
//
// Before this, a connection could be created, listed and read back without
// anything ever having opened it, so an unusable connection looked exactly like
// a working one until a real call failed — which for a scheduled script is the
// middle of a pipeline. The result is deliberately verbose on success too: a
// green tick against the wrong credential looks the same as against the right
// one, so the panel says what answered.

// TESTABLE_KINDS are the kinds the test endpoint serves. It mirrors the
// server's own knownConnectionKinds minus mcp, which keeps the richer gateway
// test.
const TESTABLE_KINDS = ["trino", "s3", "api", "graphql", "appdb"];

// canTestConnection reports whether this kind can be opened on request.
export function canTestConnection(kind: string): boolean {
  return TESTABLE_KINDS.includes(kind);
}

export function ConnectionTestButton({
  kind,
  name,
}: {
  kind: string;
  name: string;
}) {
  const test = useTestConnectionInstance();
  const [result, setResult] = useState<ConnectionTestResult | null>(null);
  const [failed, setFailed] = useState<string | null>(null);

  const handleTest = useCallback(async () => {
    setResult(null);
    setFailed(null);
    try {
      setResult(await test.mutateAsync({ kind, name }));
    } catch (err) {
      setFailed(err instanceof Error ? err.message : "Test failed");
    }
  }, [kind, name, test]);

  // A connection waiting for a secret's value was not opened, so nothing is
  // said about its upstream (#3199).
  const notTested = isNotTested(result?.error) ? result?.error : undefined;

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => void handleTest()}
          disabled={test.isPending}
        >
          <Plug className="size-4" />
          {test.isPending ? "Testing…" : "Test connection"}
        </Button>
        {notTested && <NotTested answer={notTested} />}
      </div>

      {failed && (
        <Alert variant="destructive">
          <AlertTitle>Could not run the test</AlertTitle>
          <AlertDescription>{failed}</AlertDescription>
        </Alert>
      )}

      {result && !notTested && <TestAnswer result={result} />}
    </div>
  );
}

// TestAnswer is what the opened connection said.
function TestAnswer({ result }: { result: ConnectionTestResult }) {
  return (
    <Alert variant={result.ok ? "default" : "destructive"}>
      <AlertTitle>
        {result.ok ? "The connection answered" : "The connection did not answer"}
      </AlertTitle>
      <AlertDescription className="space-y-1">
        {result.detail && <p>{result.detail}</p>}
        {result.error && <p className="font-mono text-xs break-all">{result.error}</p>}
      </AlertDescription>
    </Alert>
  );
}
