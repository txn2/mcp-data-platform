import { Lock } from "lucide-react";

import { Say } from "@/components/ui/say";

/** In place of what only the owner and administrators see. */
export const OwnerOnly = ({ what, children }: { what: string; children: React.ReactNode }) => <Say icon={Lock} title={`Only the owner and administrators can see the ${what}`}>{children}</Say>;
