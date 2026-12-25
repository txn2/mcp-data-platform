import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";

import { checkAddress, testSignIn, type CheckResult, type SignInService } from "@/api/applications/signIn";
import { Button } from "@/components/ui/button";
import { Note, Result } from "@/components/ui/say";
import { SecretField } from "@/components/ui/secret-field";
import { useDebounced } from "@/lib/useDebounced";
import { sentence } from "../words";
import { sayCheck, sayTest } from "./signInDraft";

const Said = ({ result, typed = false }: { result: CheckResult; typed?: boolean }) => {
  const { ok, text } = sayTest(result, typed);
  return <Result ok={ok}>{text}</Result>;
};

/** Looks the address up once it is typed, and says what is there. */
export function AddressCheck({ app, environment, issuer }: { app: string; environment: string; issuer: string }) {
  const settled = useDebounced(issuer, 600);
  const { data, isFetching, isError } = useQuery({ queryKey: ["sign-in-address", settled], queryFn: () => checkAddress(app, environment, settled), enabled: settled !== "", retry: false, staleTime: 60_000 });
  if (issuer === "") return null;
  if (settled !== issuer || isFetching) return <p role="status" className="text-xs text-muted-foreground">Looking for the sign-in service…</p>;
  if (isError) return <Result ok={false}>The address could not be checked just now. You can save it all the same.</Result>;
  if (!data) return null;
  return data.outcome === "found" ? <Said result={data} /> : <div role="status"><Note tone="warn">{sayCheck(data).text}</Note></div>;
}

/** The secret itself, for a service that is not saved: a stored one goes only to a service that is. */
const TypedSecret = ({ value, onChange }: { value: string; onChange: (value: string) => void }) => (
  <div className="w-full">
    <SecretField label="Secret for the test" stored={false} value={value} onChange={(next) => onChange(next ?? "")} help="This sign-in service is not saved yet, so the stored secret is not sent to it. Type the secret to test it now. It is not saved." />
  </div>
);

interface TestProps {
  app: string;
  environment: string;
  input: SignInService;
  /** The addresses of the services this application has. */
  saved: string[];
}

function useConnectionTest({ app, environment, input: { issuer, client_id, client_secret }, saved }: TestProps) {
  const [typed, setTyped] = useState("");
  const [unsaved, setUnsaved] = useState("");
  const typing = !saved.includes(issuer) || unsaved === issuer;
  const test = useMutation({
    mutationFn: () => testSignIn(app, environment, { issuer, client_id, ...(typing ? { typed_secret: typed } : { client_secret }) }).then((result) => ({ result, typing })),
    onSuccess: ({ result }) => { if (result.outcome === "not_saved") setUnsaved(issuer); },
    // It is kept nowhere, and forgotten once it was used.
    onSettled: () => setTyped(""),
  });
  const secret = typing ? typed : client_secret;
  return { typed, setTyped, typing, test, ready: [issuer, client_id, secret].every((t) => t !== "") };
}

function Tested({ test: { data, error } }: { test: ReturnType<typeof useConnectionTest>["test"] }) {
  if (error) return <Result ok={false}>The connection was not tested. {sentence(error.message)}</Result>;
  return data ? <Said result={data.result} typed={data.typing} /> : null;
}

/** Asks the sign-in service whether it knows this client, before anyone depends on it. */
export function ConnectionTest(props: TestProps) {
  const { issuer, client_id, client_secret } = props.input;
  const asked = `${issuer}\n${client_id}\n${client_secret}`;
  const [of, setOf] = useState("");
  const { typed, setTyped, typing, test, ready } = useConnectionTest(props);
  // An answer about other values says nothing of these.
  const mine = of === asked && typed === "";
  const missing = `Fill in the address, the client ID and the ${typing ? "secret for the test" : "client secret"} first.`;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-1.5">
      {typing && issuer !== "" && <TypedSecret value={typed} onChange={setTyped} />}
      <Button type="button" variant="outline" busy={test.isPending && "Testing…"} reason={ready ? undefined : missing} onClick={() => { setOf(asked); test.mutate(); }}>Test the connection</Button>
      {mine && <Tested test={test} />}
    </div>
  );
}
