import type { ComponentProps } from "react";

import { Table } from "@/components/ui/table";

/** A table in a written text, with the look of the text. One that is wider than the text moves inside its own box, by keyboard too. */
export const TableBox = ({ node: _node, ...table }: ComponentProps<"table"> & { node?: unknown }) => <div data-grid><Table {...table} /></div>;
