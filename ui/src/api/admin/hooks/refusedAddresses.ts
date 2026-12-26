import { useMutation } from "@tanstack/react-query";

import { saveSetting } from "./settingSections";

export interface AddressAnswer {
  host: string;
  /** Where the name leads. */
  address?: string;
  refused: boolean;
  not_found: boolean;
  /** The answer in sentences. */
  says: string;
}

/** Whether the platform refuses to connect to an address, and by which rule (#3525). Nothing is connected to. */
export const useCheckAddress = () => useMutation({ mutationFn: (address: string) => saveSetting<AddressAnswer>("/settings/refused-addresses/check", { address }, undefined, "POST") });
