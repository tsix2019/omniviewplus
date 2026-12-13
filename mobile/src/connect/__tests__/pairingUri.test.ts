import {
  normalizePairCode,
  pairingFromParams,
  parsePairingUri,
} from "../pairingUri";

const KEY = "AbCdEfGhIjKlMnOpQrSt_-";
const U = "https%3A%2F%2Fhub.example.com%2F";

describe("normalizePairCode", () => {
  it("accepts 8 digits, ignoring spaces and dashes", () => {
    expect(normalizePairCode("12345678")).toBe("12345678");
    expect(normalizePairCode(" 1234-5678 ")).toBe("12345678");
    expect(normalizePairCode("1234 5678")).toBe("12345678");
  });

  it("rejects anything else", () => {
    expect(normalizePairCode("1234567")).toBeNull();
    expect(normalizePairCode("123456789")).toBeNull();
    expect(normalizePairCode("1234567x")).toBeNull();
    expect(normalizePairCode("ABCD5678")).toBeNull();
    expect(normalizePairCode("")).toBeNull();
  });
});

describe("parsePairingUri", () => {
  it("reads the address, the code and the key", () => {
    expect(parsePairingUri(`ovp://pair?u=${U}&c=12345678&k=${KEY}`)).toEqual({
      baseUrl: "https://hub.example.com",
      code: "12345678",
      key: KEY,
      insecure: false,
    });
  });

  it("marks http addresses and accepts any parameter order and case of the scheme", () => {
    expect(
      parsePairingUri(
        `OVP://pair?k=${KEY}&c=12345678&u=http%3A%2F%2F192.168.1.10%3A4399`,
      ),
    ).toEqual({
      baseUrl: "http://192.168.1.10:4399",
      code: "12345678",
      key: KEY,
      insecure: true,
    });
  });

  it.each([
    ["not a pairing scheme", "https://hub.example.com"],
    ["unknown scheme", `http://pair?u=${U}&c=12345678&k=${KEY}`],
    ["unknown host", `ovp://other?u=${U}&c=12345678&k=${KEY}`],
    ["host with a suffix", `ovp://pair.evil.com?u=${U}&c=12345678&k=${KEY}`],
    ["host with user info", `ovp://x@pair?u=${U}&c=12345678&k=${KEY}`],
    ["no parameters", "ovp://pair"],
    ["missing key", `ovp://pair?u=${U}&c=12345678`],
    ["missing code", `ovp://pair?u=${U}&k=${KEY}`],
    ["missing address", `ovp://pair?c=12345678&k=${KEY}`],
    ["short code", `ovp://pair?u=${U}&c=1234&k=${KEY}`],
    ["short key", `ovp://pair?u=${U}&c=12345678&k=${KEY.slice(1)}`],
    ["long key", `ovp://pair?u=${U}&c=12345678&k=${KEY}x`],
    [
      "key with a bad character",
      `ovp://pair?u=${U}&c=12345678&k=${KEY.slice(1)}!`,
    ],
    ["unknown extra parameter", `ovp://pair?u=${U}&c=12345678&k=${KEY}&x=1`],
    ["repeated parameter", `ovp://pair?u=${U}&u=${U}&c=12345678&k=${KEY}`],
    ["repeated code", `ovp://pair?u=${U}&c=12345678&c=12345678&k=${KEY}`],
    ["repeated key", `ovp://pair?u=${U}&c=12345678&k=${KEY}&k=${KEY}`],
    ["fragment", `ovp://pair?u=${U}&c=12345678&k=${KEY}#x`],
    ["fragment after a parameter", `ovp://pair?u=${U}&c=12345678#&k=${KEY}`],
    ["ftp hub", `ovp://pair?u=ftp%3A%2F%2Fhub.example.com&c=12345678&k=${KEY}`],
    [
      "hub with user info",
      `ovp://pair?u=https%3A%2F%2Fuser%3Apw%40hub.example.com&c=12345678&k=${KEY}`,
    ],
    ["bad escape", `ovp://pair?u=%E0%A4%A&c=12345678&k=${KEY}`],
  ])("rejects %s", (_name, data) => {
    expect(parsePairingUri(data)).toBeNull();
  });
});

describe("pairingFromParams", () => {
  it("reads router params, taking the first of repeated values", () => {
    expect(
      pairingFromParams({
        u: ["https://hub.example.com", "https://evil.example.com"],
        c: "12345678",
        k: KEY,
      }),
    ).toEqual({
      baseUrl: "https://hub.example.com",
      code: "12345678",
      key: KEY,
      insecure: false,
    });
    expect(
      pairingFromParams({ u: "https://hub.example.com", k: KEY }),
    ).toBeNull();
    expect(
      pairingFromParams({ u: "https://hub.example.com", c: "12345678" }),
    ).toBeNull();
  });
});
