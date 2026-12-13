import { ApiError } from "@/api/errors";

import { connectErrorKey, needsTotp } from "../errors";

function http(status: number, code?: string): ApiError {
  return new ApiError({ kind: "http", status, code });
}

describe("connectErrorKey", () => {
  it("handles transport problems", () => {
    expect(connectErrorKey(new Error("boom"), "login")).toBe("errors.unknown");
    expect(connectErrorKey(new ApiError({ kind: "network" }), "login")).toBe(
      "errors.network",
    );
    expect(connectErrorKey(new ApiError({ kind: "timeout" }), "pair")).toBe(
      "errors.timeout",
    );
    expect(
      connectErrorKey(
        new ApiError({ kind: "bad_response", status: 200 }),
        "pair",
      ),
    ).toBe("errors.not_hub");
  });

  it("recognizes hubs without the mobile API", () => {
    expect(connectErrorKey(http(404, "not_found"), "login")).toBe(
      "errors.hub_too_old",
    );
    expect(connectErrorKey(http(404, "not_found"), "pair")).toBe(
      "errors.hub_too_old",
    );
    expect(connectErrorKey(http(405), "pair")).toBe("errors.hub_too_old");
  });

  it("explains login failures with the hub code as key", () => {
    expect(connectErrorKey(http(401, "invalid_credentials"), "login")).toBe(
      "errors.invalid_credentials",
    );
    expect(connectErrorKey(http(401, "totp_required"), "login")).toBe(
      "errors.totp_required",
    );
    expect(connectErrorKey(http(401, "invalid_totp"), "login")).toBe(
      "errors.invalid_totp",
    );
    expect(connectErrorKey(http(429, "locked"), "login")).toBe("errors.locked");
    expect(
      connectErrorKey(http(403, "password_change_required"), "login"),
    ).toBe("errors.password_change_required");
    expect(connectErrorKey(http(500, "internal"), "login")).toBe(
      "errors.internal",
    );
  });

  it("explains pairing failures", () => {
    expect(connectErrorKey(http(401, "invalid_pair_code"), "pair")).toBe(
      "errors.invalid_pair_code",
    );
    expect(connectErrorKey(http(403, "password_change_required"), "pair")).toBe(
      "errors.password_change_required",
    );
    expect(connectErrorKey(http(409, "setup_required"), "pair")).toBe(
      "errors.setup_required",
    );
    expect(connectErrorKey(http(429, "rate_limited"), "pair")).toBe(
      "errors.rate_limited",
    );
    expect(connectErrorKey(http(400, "bad_request"), "pair")).toBe(
      "errors.unknown",
    );
    expect(connectErrorKey(http(503), "pair")).toBe("errors.internal");
  });

  it("explains the 20-phone limit in both modes", () => {
    expect(connectErrorKey(http(409, "too_many_devices"), "pair")).toBe(
      "errors.too_many_devices",
    );
    expect(connectErrorKey(http(409, "too_many_devices"), "login")).toBe(
      "errors.too_many_devices",
    );
  });

  it("explains that password sign-in is disabled", () => {
    expect(connectErrorKey(http(403, "password_login_disabled"), "login")).toBe(
      "errors.password_login_disabled",
    );
  });
});

describe("needsTotp", () => {
  it("is true only for totp_required", () => {
    expect(needsTotp(http(401, "totp_required"))).toBe(true);
    expect(needsTotp(http(401, "invalid_totp"))).toBe(false);
    expect(needsTotp(new Error("totp_required"))).toBe(false);
  });
});
