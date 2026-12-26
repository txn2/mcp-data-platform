import { Note } from "@/components/ui/say";

export const NO_KEY = "The server has no encryption key";

/** Nothing can be stored without a key to encrypt it. */
export const NoKey = () => <Note tone="warn" title="Values cannot be saved.">The server has no encryption key. Set <code className="font-mono text-code">ENCRYPTION_KEY</code> on the server and restart it.</Note>;
