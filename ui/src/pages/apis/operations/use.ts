import type { ReactNode } from "react";

import type { CallAnswer, OperationDetail, Values } from "@/api/apis/operations";
import type { Picked } from "@/lib/upload";

/** One way to write the request. */
export interface RequestForm {
  id: string;
  label: string;
  text: string;
  /** What it needs, and what to put in. */
  note: ReactNode;
}

/** What a person gave a call: its values, and files by the name of their field. */
export interface Given extends Values {
  files?: Record<string, Picked>;
}

/** What can be done with the operations of one source. A page says it once, for every operation. */
export interface OperationUse {
  forms: (op: OperationDetail, given?: Given) => RequestForm[];
  /** What the form that was chosen last is kept under. */
  remembers: string;
  /** Sending a real call from the page, where that is possible. */
  tryIt?: (op: OperationDetail) => {
    /** What it reads from or changes. */
    target: ReactNode;
    /** Whose rights count, for a call that only reads. */
    rules: string;
    /** Said with the warning before a call that changes something. */
    warns?: string;
    send: (given: Given) => Promise<CallAnswer>;
  } | undefined;
}
