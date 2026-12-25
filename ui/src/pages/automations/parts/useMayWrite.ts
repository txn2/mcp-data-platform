import { useAuthStore } from "@/stores/auth";

const TOOL = "manage_script";

/** Whether the reader's persona may create automations and change their code, names and handlers. The server refuses it otherwise. */
export const useMayWrite = (): boolean => useAuthStore((s) => s.isAdmin() || Boolean(s.user?.tools?.includes(TOOL)));

/** Said where somebody would look for it. */
export const MAY_NOT_WRITE = "Your persona does not let you write automations. An administrator can change that.";
