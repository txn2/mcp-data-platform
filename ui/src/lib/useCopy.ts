import { useEffect, useRef, useState } from "react";

export type Copied = "" | "yes" | "no";

/** Copies text and says truly whether it worked: a browser may refuse. */
export function useCopy(): { copied: Copied; copy: (text: string) => void; reset: () => void } {
  const [copied, setCopied] = useState<Copied>("");
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  const copy = (text: string) => {
    clearTimeout(timer.current);
    const worked = () => {
      setCopied("yes");
      timer.current = setTimeout(() => setCopied(""), 2000);
    };
    // Outside a secure page the browser has no clipboard at all.
    const write = navigator.clipboard ? navigator.clipboard.writeText(text) : Promise.reject(new Error("no clipboard"));
    write.then(worked, () => setCopied("no"));
  };
  return { copied, copy, reset: () => setCopied("") };
}
