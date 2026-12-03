import { useVendorLibraries, type VendorLibrary } from "@/api/portal/hooks/vendorTemplates";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";

// VendorLibraryNotices is what an automation's vendor libraries say (#2880):
// a newer version of one it loads, or that the library's catalog is no longer
// trusted. Either way the automation keeps running the version it loads.

export function libraryNotice(l: VendorLibrary): { title: string; body: string } | null {
  const vendor = l.vendor || l.name.split("/")[0];
  if (!l.trusted) {
    return {
      title: "Vendor no longer trusted",
      body: `${vendor}'s catalog has no trusted connection. This automation keeps running version ${l.version} of lib:${l.name}. No automation can start loading a ${vendor} library until a connection is trusted again.`,
    };
  }
  if (l.latest > l.version) {
    return {
      title: "A newer vendor library",
      body: `This automation loads lib:${l.name} version ${l.version}. Version ${l.latest} is available: change the version its source loads to use it.`,
    };
  }
  return null;
}

export function VendorLibraryNotices({ scriptId }: { scriptId: string }) {
  const { data: libraries } = useVendorLibraries(scriptId);
  const notices = (libraries ?? []).flatMap((l) => {
    const n = libraryNotice(l);
    return n ? [{ key: l.name, ...n, warn: !l.trusted }] : [];
  });
  if (notices.length === 0) return null;
  return (
    <div className="space-y-2">
      {notices.map((n) => (
        <Alert key={n.key} variant={n.warn ? "warning" : "default"}>
          <AlertTitle>{n.title}</AlertTitle>
          <AlertDescription>{n.body}</AlertDescription>
        </Alert>
      ))}
    </div>
  );
}
