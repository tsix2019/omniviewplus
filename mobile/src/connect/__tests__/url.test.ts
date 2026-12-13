import { normalizeHubUrl } from "../url";

describe("normalizeHubUrl", () => {
  it("reports empty input", () => {
    expect(normalizeHubUrl("")).toEqual({ ok: false, reason: "empty" });
    expect(normalizeHubUrl("   ")).toEqual({ ok: false, reason: "empty" });
  });

  it("defaults to https and drops trailing slashes", () => {
    expect(normalizeHubUrl("mon.example.com")).toEqual({
      ok: true,
      url: "https://mon.example.com",
      insecure: false,
    });
    expect(normalizeHubUrl(" https://mon.example.com/// ")).toEqual({
      ok: true,
      url: "https://mon.example.com",
      insecure: false,
    });
    expect(normalizeHubUrl("localhost:4399")).toEqual({
      ok: true,
      url: "https://localhost:4399",
      insecure: false,
    });
  });

  it("flags plain http as insecure", () => {
    expect(normalizeHubUrl("HTTP://192.168.1.10:4399/")).toEqual({
      ok: true,
      url: "http://192.168.1.10:4399",
      insecure: true,
    });
    expect(normalizeHubUrl("http://[::1]:4399")).toEqual({
      ok: true,
      url: "http://[::1]:4399",
      insecure: true,
    });
  });

  it("drops the default port", () => {
    expect(normalizeHubUrl("https://x.example.com:443")).toMatchObject({
      url: "https://x.example.com",
    });
    expect(normalizeHubUrl("http://x.example.com:80/")).toMatchObject({
      url: "http://x.example.com",
    });
    expect(normalizeHubUrl("http://x.example.com:443")).toMatchObject({
      url: "http://x.example.com:443",
    });
  });

  it("lower-cases the host but keeps the path", () => {
    expect(normalizeHubUrl("https://Example.COM/OVP/")).toEqual({
      ok: true,
      url: "https://example.com/OVP",
      insecure: false,
    });
  });

  it.each([
    "ftp://example.com",
    "javascript:alert(1)",
    "file:///etc/passwd",
    "https://example.com/\u202Eevil",
    "https://example.com/a\u0000b",
    `https://example.com/${"a".repeat(2100)}`,
    "javascript://example.com",
    "ovp://example.com",
    "https://",
    "https://exa mple.com",
    "https://example.com:0",
    "https://example.com:99999",
    "https://example.com:",
    "https://example.com?x=1",
    "https://example.com/a?x=1",
    "https://example.com/#top",
    "https://-bad.example.com",
    "https://[::1",
  ])("rejects %s", (input) => {
    expect(normalizeHubUrl(input)).toEqual({ ok: false, reason: "invalid" });
  });

  it.each([
    "https://user@example.com",
    "https://user:pass@example.com",
    "http://user:pass@192.168.1.10:4399/ovp",
    "user@example.com",
    "https://example.com@evil.example.com",
    "https://:pass@example.com",
    "https://example.com/a@b",
  ])("rejects an address with user info: %s", (input) => {
    expect(normalizeHubUrl(input)).toEqual({ ok: false, reason: "invalid" });
  });
});
