import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { GatewayConfigForm } from "./GatewayConfigForm";
import { MissingKeys } from "./fields";

// A refused save marks each field whose key it named as required (#3248),
// as the approved mockup draws it: the field invalid with "Required" under it.
describe("fields a refusal names (#3248)", () => {
  it("marks each named field Required and leaves the others alone", () => {
    render(
      <MissingKeys.Provider value={["endpoint", "oauth_token_url"]}>
        <GatewayConfigForm config={{ auth_mode: "oauth", oauth_grant: "client_credentials" }} onChange={vi.fn()} />
      </MissingKeys.Provider>,
    );
    const endpoint = screen.getByLabelText(/^Endpoint/);
    expect(endpoint.getAttribute("aria-invalid")).toBe("true");
    const note = document.getElementById(endpoint.getAttribute("aria-describedby")?.split(" ")[0] ?? "");
    expect(note?.textContent).toBe("Required");
    const tokenURL = screen.getByLabelText(/^Token URL/);
    expect(tokenURL.getAttribute("aria-invalid")).toBe("true");
    expect(screen.getByLabelText(/^Client ID/).getAttribute("aria-invalid")).toBeNull();
  });

  it("marks nothing with no refusal", () => {
    render(<GatewayConfigForm config={{ auth_mode: "oauth" }} onChange={vi.fn()} />);
    expect(screen.getByLabelText(/^Endpoint/).getAttribute("aria-invalid")).toBeNull();
    expect(screen.queryByText("Required")).toBeNull();
  });
});
