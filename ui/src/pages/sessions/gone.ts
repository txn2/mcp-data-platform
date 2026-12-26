import { ApiError as AdminError } from "@/api/admin/client";
import { ApiError } from "@/api/portal/client";

/** It is not there, or not for this reader: the server does not say which. */
export const isGone = (error: unknown) => (error instanceof ApiError || error instanceof AdminError) && error.status === 404;
