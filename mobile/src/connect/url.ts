export type HubUrlCheck =
  | { ok: true; url: string; insecure: boolean }
  | { ok: false; reason: "empty" | "invalid" };

const SCHEME = /^([a-z][a-z0-9+.-]*):\/\//i;
const HOST =
  /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$/;
const IPV6 = /^\[[0-9a-f:.]+\]$/;
// No whitespace, query, fragment, user info, control or format (bidi) characters.
const PATH = /^(\/[^\s?#@\p{Cc}\p{Cf}]*)?$/u;
const MAX_LENGTH = 2048;

const INVALID: HubUrlCheck = { ok: false, reason: "invalid" };

function validPort(port: string): boolean {
  if (!/^\d{1,5}$/.test(port)) return false;
  const value = Number(port);
  return value >= 1 && value <= 65535;
}

// The authority is host[:port]. User info ("user@", "user:pass@") never
// matches: '@' is not a host character (decision P3-r).
function validAuthority(authority: string): boolean {
  if (authority.startsWith("[")) {
    const end = authority.indexOf("]");
    if (end === -1 || !IPV6.test(authority.slice(0, end + 1))) return false;
    const rest = authority.slice(end + 1);
    return rest === "" || (rest.startsWith(":") && validPort(rest.slice(1)));
  }
  const colon = authority.indexOf(":");
  const host = colon === -1 ? authority : authority.slice(0, colon);
  return (
    HOST.test(host) && (colon === -1 || validPort(authority.slice(colon + 1)))
  );
}

/**
 * Turns what the user typed (or what a QR code carried) into a hub base URL.
 * Without a scheme https is assumed; plain http is allowed but flagged so the
 * UI can warn and ask for confirmation. Addresses with user info, a query or
 * a fragment are refused.
 */
export function normalizeHubUrl(input: string): HubUrlCheck {
  const trimmed = input.trim();
  if (trimmed === "") return { ok: false, reason: "empty" };
  if (trimmed.length > MAX_LENGTH) return INVALID;

  const scheme = SCHEME.exec(trimmed);
  const protocol = scheme ? scheme[1].toLowerCase() : "https";
  if (protocol !== "http" && protocol !== "https") return INVALID;

  const rest = scheme ? trimmed.slice(scheme[0].length) : trimmed;
  const slash = rest.indexOf("/");
  // The default port is dropped so that one hub has one address (re-pairing matches by address).
  const defaultPort = protocol === "https" ? ":443" : ":80";
  let authority = (slash === -1 ? rest : rest.slice(0, slash)).toLowerCase();
  const path = slash === -1 ? "" : rest.slice(slash);
  if (!validAuthority(authority) || !PATH.test(path)) return INVALID;

  if (authority.endsWith(defaultPort))
    authority = authority.slice(0, -defaultPort.length);
  return {
    ok: true,
    url: `${protocol}://${authority}${path}`.replace(/\/+$/, ""),
    insecure: protocol === "http",
  };
}
