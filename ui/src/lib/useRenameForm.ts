import { useState } from "react";
import { useDebounced } from "@/lib/useDebounced";

// useRenameForm is what a rename dialog (#2875) keeps: the name typed, the
// problem the naming rule finds in it as it is typed, and the name worth
// asking the server about once typing stops. answer reads the server's
// preview for exactly the name now in the field.

interface Preview {
  to: string;
  problem?: string;
}

export function useRenameForm(ruleProblem: (name: string) => string) {
  const [name, setName] = useState("");
  const [failure, setFailure] = useState<string | null>(null);
  const clean = name.trim();
  const local = clean ? ruleProblem(clean) : "";
  const asked = useDebounced(local === "" ? clean : "", 250);
  const answer = <P extends Preview>(preview: P | undefined) => {
    const ready = preview?.to === clean ? preview : undefined;
    return { ready, problem: local || ready?.problem || "" };
  };
  return { name, setName, clean, asked, answer, failure, setFailure };
}

/** failureText is what a failed rename says. */
export function failureText(e: unknown, fallback: string): string {
  return e instanceof Error && e.message ? e.message : fallback;
}
