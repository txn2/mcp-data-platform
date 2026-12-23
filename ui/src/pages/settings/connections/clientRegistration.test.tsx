import { useState } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { GatewayConfigForm } from "./GatewayConfigForm";
import {
  registrationRefusal,
  withGrant,
  withOAuth,
  withRegistration,
  withoutRegistration,
} from "./clientRegistration";

// Form is the mcp form with the state the editor holds for it.
function Form({ initial }: { initial: Record<string, unknown> }) {
  const [config, setConfig] = useState(initial);
  return (
    <>
      <GatewayConfigForm config={config} onChange={setConfig} />
      <output data-testid="config">{JSON.stringify(config)}</output>
    </>
  );
}
const sent = () => JSON.parse(screen.getByTestId("config").textContent ?? "{}");
const signIn = { auth_mode: "oauth", oauth_grant: "authorization_code" };

describe("a new mcp connection's client (#3249)", () => {
  it("is registered automatically once OAuth is chosen", () => {
    expect(withOAuth({ endpoint: "https://m.example.com" })).toEqual({
      endpoint: "https://m.example.com",
      ...signIn,
      oauth_registration: "automatic",
    });
  });

  it("stays the client a connection already has", () => {
    const typed = { ...signIn, oauth_client_id: "mine" };
    expect(withOAuth(typed)).toEqual(typed);
    expect(withGrant(typed, "authorization_code")).toEqual(typed);
  });

  it("follows the grant: only a browser sign-in registers", () => {
    const config = withOAuth({});
    const machine = withGrant(config, "client_credentials");
    expect(machine).toEqual({ auth_mode: "oauth", oauth_grant: "client_credentials" });
    expect(withGrant(machine, "authorization_code")).toEqual(config);
  });

  it("asks for no address, client id or secret", () => {
    render(<Form initial={withOAuth({})} />);
    expect(screen.getByLabelText("Register automatically")).toBeChecked();
    for (const label of ["Authorization URL", "Token URL", "Client ID", "Client Secret"]) {
      expect(screen.queryByLabelText(label)).toBeNull();
    }
    expect(screen.getByPlaceholderText("What the server asks for")).toBeInTheDocument();
    expect(
      screen.getByText("The sign-in addresses are read from the server when you save."),
    ).toBeInTheDocument();
  });
});

describe("choosing between the two (#3249)", () => {
  it("brings back what was entered", () => {
    render(<Form initial={{ ...signIn, oauth_token_url: "https://i.example.com/t", oauth_client_id: "mine", oauth_scope: "a b" }} />);
    expect(screen.getByLabelText("Client id and secret")).toBeChecked();
    fireEvent.click(screen.getByLabelText("Register automatically"));
    expect(sent()).toEqual({ ...signIn, oauth_scope: "a b", oauth_registration: "automatic" });
    fireEvent.click(screen.getByLabelText("Client id and secret"));
    expect(sent()).toEqual({ ...signIn, oauth_scope: "a b", oauth_token_url: "https://i.example.com/t", oauth_client_id: "mine" });
  });

  it("leaves nothing of a registration on a client entered by hand", () => {
    const registered = {
      ...withRegistration(signIn),
      oauth_registration_details: { method: "registered" },
      oauth_registration_access_token: "[REDACTED]",
      oauth_client_id: "c1",
      oauth_client_secret: "[REDACTED]",
      oauth_endpoint_auth_style: "header",
    };
    expect(withoutRegistration(registered)).toEqual(signIn);
  });

  it("is not offered for a machine-to-machine grant", () => {
    render(<Form initial={{ auth_mode: "oauth", oauth_grant: "client_credentials" }} />);
    expect(screen.queryByText("Register automatically")).toBeNull();
  });
});

describe("registrationRefusal", () => {
  it("reads only the refusals of a registration", () => {
    const urn = (code: string) => ({ type: `urn:mcp-data-platform:problem:${code}` });
    expect(registrationRefusal(urn("registration-not-trusted"))).toBe("registration-not-trusted");
    expect(registrationRefusal(urn("missing-required"))).toBeNull();
    expect(registrationRefusal({ type: "about:blank" })).toBeNull();
    expect(registrationRefusal(undefined)).toBeNull();
  });
});
