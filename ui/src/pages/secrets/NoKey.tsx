import { Note } from "@/components/ui/say";

export const NO_KEY = "The server has no key to encrypt it";

/** Nothing can be stored without a key to encrypt it. */
export const NoKey = () => <Note tone="warn" title="No value can be saved.">The server has no key to encrypt it. Set <code className="font-mono text-code">ENCRYPTION_KEY</code> on the server and start it again.</Note>;
