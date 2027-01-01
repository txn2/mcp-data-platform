import { Button } from "@/components/ui/button";
import { inBase } from "@/lib/inApp";
import { Buttons, Card, GateTitle } from "@/pages/gate/Frame";
import { APP } from "./downloads";

/** The start of the portal. */
export const PORTAL = inBase("/");

/** This deployment does not let the app in. */
export function TurnedOff({ portal }: { portal: string }) {
  return (
    <Card>
      <GateTitle>{APP} is turned off for {portal}</GateTitle>
      <p>You can use {portal} in your browser. To use the app, ask an administrator to turn it on.</p>
      <Buttons><Button asChild size="lg" wrap className="text-center"><a href={PORTAL}>Open {portal}</a></Button></Buttons>
    </Card>
  );
}
