import { Badge } from "@/components/ui/badge";

// What a connection's page says while a secret it sends has no value (#3199).

/** isWaiting reports whether a connection sends a secret that has no value yet. */
export function isWaiting(connection: { waiting_for?: string[] }): boolean {
  return (connection.waiting_for?.length ?? 0) > 0;
}

/** NOT_TESTED opens the answer of a connection test that sent nothing because
 * of it (internal/connsecretref.NotTested). */
const NOT_TESTED = "Not tested:";

/** isNotTested reports whether a test's answer is that nothing was tested. */
export function isNotTested(answer: string | undefined): answer is string {
  return answer?.startsWith(NOT_TESTED) ?? false;
}

/** NotTested is that answer, beside the button that asked. */
export function NotTested({ answer }: { answer: string }) {
  return (
    <Badge variant="warning" role="status" className="shrink whitespace-normal">
      {answer}
    </Badge>
  );
}

/** WaitingFor names the secrets a connection waits for, and opens the page
 * each value is entered on. It shows nothing for one that waits for none. */
export function WaitingFor({ secrets, onNavigate }: { secrets: string[] | undefined; onNavigate: (path: string) => void }) {
  if (!secrets || secrets.length === 0) return null;
  const open = (name: string) => () => onNavigate(`/admin/secrets/${encodeURIComponent(name)}`);
  const one = secrets.length === 1;
  return (
    <section
      aria-label="Waiting for a value"
      className="rounded-lg border border-amber-500/60 bg-amber-500/10 px-4 py-3 text-sm text-amber-800 dark:text-amber-300"
    >
      <p className="font-semibold">
        Waiting for{" "}
        {secrets.map((name, i) => (
          <span key={name}>
            {i > 0 && (i === secrets.length - 1 ? " and " : ", ")}
            <SecretLink onClick={open(name)}>{name}</SecretLink>
          </span>
        ))}
      </p>
      <p className="mt-1">
        {one
          ? "This connection sends a secret that has no value yet. Calls are refused until an administrator enters it. "
          : "This connection sends secrets that have no value yet. Calls are refused until an administrator enters them. "}
        {one && <SecretLink onClick={open(secrets[0]!)}>Enter the value</SecretLink>}
      </p>
    </section>
  );
}

function SecretLink({ onClick, children }: { onClick: () => void; children: React.ReactNode }) {
  return (
    <button type="button" onClick={onClick} className="break-all text-left text-primary underline-offset-4 hover:underline">
      {children}
    </button>
  );
}
