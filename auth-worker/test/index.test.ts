import { describe, expect, it, vi } from "vitest";
import { handle, TOKEN_URL, type Env } from "../src/index";

// All values are fake.
const env: Env = { HEVY_CLIENT_ID: "fake-client-id", HEVY_CLIENT_SECRET: "fake-client-secret" };
const STATE = "abcdefghijklmnopqrstuv.54321";

const tokenReply = {
  access_token: "fake-access",
  token_type: "Bearer",
  expires_in: 3600,
  refresh_token: "fake-refresh",
  user_id: "fake-user-id",
  username: "fake_user",
  profile_pic: "https://example.test/pic.jpg",
};

function mockFetch(status: number, body: unknown) {
  return vi.fn(async (_url: unknown, _init?: RequestInit) =>
    new Response(typeof body === "string" ? body : JSON.stringify(body), { status }),
  );
}

const get = (path: string) => new Request(`https://auth.example.test${path}`);
const post = (path: string, body: string, type = "application/json") =>
  new Request(`https://auth.example.test${path}`, { method: "POST", headers: { "content-type": type }, body });

function sentForm(f: ReturnType<typeof mockFetch>): URLSearchParams {
  const init = f.mock.calls[0]![1]!;
  return new URLSearchParams(init.body as string);
}

describe("/callback", () => {
  it("exchanges the code and hands the tokens to the loopback listener only", async () => {
    const f = mockFetch(200, tokenReply);
    const res = await handle(get(`/callback?code=fake-code&state=${STATE}`), env, f as unknown as typeof fetch);
    expect(res.status).toBe(200);

    expect(f).toHaveBeenCalledTimes(1);
    expect(f.mock.calls[0]![0]).toBe(TOKEN_URL);
    const sent = sentForm(f);
    expect(Object.fromEntries(sent)).toEqual({
      grant_type: "authorization_code",
      code: "fake-code",
      client_id: "fake-client-id",
      client_secret: "fake-client-secret",
    });

    const html = await res.text();
    expect(html).toContain('<form id="f" method="post" action="http://127.0.0.1:54321/">');
    for (const [k, v] of [
      ["state", STATE],
      ["access_token", "fake-access"],
      ["refresh_token", "fake-refresh"],
      ["expires_in", "3600"],
      ["user_id", "fake-user-id"],
      ["username", "fake_user"],
    ]) {
      expect(html).toContain(`name="${k}" value="${v}"`);
    }
    expect(html).not.toContain("profile_pic");
    // the client secret must never reach the browser
    expect(html).not.toContain("fake-client-secret");
    // every action target is the loopback address; nothing else can be posted to
    expect([...html.matchAll(/action="([^"]*)"/g)].map((m) => m[1])).toEqual(["http://127.0.0.1:54321/"]);
    const csp = res.headers.get("content-security-policy")!;
    expect(csp).toContain("form-action http://127.0.0.1:54321/");
    expect(csp).toContain("default-src 'none'");
    expect(res.headers.get("cache-control")).toBe("no-store");
    expect(res.headers.get("referrer-policy")).toBe("no-referrer");
    expect(res.headers.get("access-control-allow-origin")).toBeNull();
  });

  it("uses a fresh CSP nonce for every response", async () => {
    const f = mockFetch(200, tokenReply);
    const a = await handle(get(`/callback?code=c&state=${STATE}`), env, f as unknown as typeof fetch);
    const b = await handle(get(`/callback?code=c&state=${STATE}`), env, f as unknown as typeof fetch);
    const nonce = (r: Response) => /nonce-([A-Za-z0-9]+)/.exec(r.headers.get("content-security-policy")!)![1];
    expect(nonce(a)).not.toBe(nonce(b));
    expect(await a.text()).toContain(`<script nonce="${nonce(a)}">`);
  });

  it("escapes values that end up in the page", async () => {
    const f = mockFetch(200, { ...tokenReply, username: '"><script>alert(1)</script>' });
    const html = await (await handle(get(`/callback?code=c&state=${STATE}`), env, f as unknown as typeof fetch)).text();
    expect(html).not.toContain("<script>alert(1)");
    expect(html).toContain("&#34;&#62;&#60;script");
  });

  it.each([
    ["no state", "/callback?code=c"],
    ["state without a port", "/callback?code=c&state=abcdefghijklmnopqrstuv"],
    ["short nonce", "/callback?code=c&state=abc.54321"],
    ["privileged port", "/callback?code=c&state=abcdefghijklmnopqrstuv.80"],
    ["port out of range", "/callback?code=c&state=abcdefghijklmnopqrstuv.70000"],
    ["host smuggled in state", "/callback?code=c&state=abcdefghijklmnopqrstuv.54321@evil.test"],
    ["non-numeric port", "/callback?code=c&state=abcdefghijklmnopqrstuv.http"],
  ])("refuses a bad state (%s) without calling Hevy or posting anywhere", async (_n, path) => {
    const f = mockFetch(200, tokenReply);
    const res = await handle(get(path), env, f as unknown as typeof fetch);
    expect(res.status).toBe(400);
    expect(f).not.toHaveBeenCalled();
    expect(await res.text()).not.toContain("<form");
  });

  it("tells the listener when the user declines", async () => {
    const f = mockFetch(200, tokenReply);
    const html = await (await handle(get(`/callback?error=access_denied&state=${STATE}`), env, f as unknown as typeof fetch)).text();
    expect(f).not.toHaveBeenCalled();
    expect(html).toContain('name="error" value="access_denied"');
    expect(html).not.toContain("access_token");
  });

  it("does not echo an odd error value", async () => {
    const f = mockFetch(200, tokenReply);
    const html = await (await handle(get(`/callback?error=%3Cb%3Ehi&state=${STATE}`), env, f as unknown as typeof fetch)).text();
    expect(html).not.toContain("<b>");
    expect(html).toContain('name="error" value="access_denied"');
  });

  it("reports a failed exchange to the listener without leaking Hevy's reply", async () => {
    const f = mockFetch(400, { error: "invalid_grant", detail: "secret-ish text" });
    const html = await (await handle(get(`/callback?code=bad&state=${STATE}`), env, f as unknown as typeof fetch)).text();
    expect(html).toContain('name="error" value="token_exchange_failed"');
    expect(html).not.toContain("secret-ish");
  });

  it("treats a token reply without both tokens as a failure", async () => {
    const f = mockFetch(200, { access_token: "fake-access" });
    const html = await (await handle(get(`/callback?code=c&state=${STATE}`), env, f as unknown as typeof fetch)).text();
    expect(html).toContain("token_exchange_failed");
    expect(html).not.toContain("fake-access");
  });

  it("survives a network failure talking to Hevy", async () => {
    const f = vi.fn(async () => {
      throw new Error("boom");
    });
    const html = await (await handle(get(`/callback?code=c&state=${STATE}`), env, f as unknown as typeof fetch)).text();
    expect(html).toContain("token_exchange_failed");
  });

  it("refuses non-GET", async () => {
    const res = await handle(post(`/callback?code=c&state=${STATE}`, "{}"), env, mockFetch(200, tokenReply) as unknown as typeof fetch);
    expect(res.status).toBe(405);
    expect(res.headers.get("allow")).toBe("GET");
  });
});

describe("/refresh", () => {
  it("returns only the token fields and sends the secret to Hevy", async () => {
    const f = mockFetch(200, { ...tokenReply, refresh_token: "fake-refresh-2" });
    const res = await handle(post("/refresh", JSON.stringify({ refresh_token: "fake-refresh-1" })), env, f as unknown as typeof fetch);
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({
      access_token: "fake-access",
      refresh_token: "fake-refresh-2",
      expires_in: 3600,
      token_type: "Bearer",
    });
    expect(Object.fromEntries(sentForm(f))).toEqual({
      grant_type: "refresh_token",
      refresh_token: "fake-refresh-1",
      client_id: "fake-client-id",
      client_secret: "fake-client-secret",
    });
    expect(res.headers.get("cache-control")).toBe("no-store");
    expect(res.headers.get("access-control-allow-origin")).toBeNull();
  });

  it("maps a rejected refresh token to invalid_grant", async () => {
    const f = mockFetch(400, { error: "invalid_grant" });
    const res = await handle(post("/refresh", JSON.stringify({ refresh_token: "used" })), env, f as unknown as typeof fetch);
    expect(res.status).toBe(400);
    expect(await res.json()).toEqual({ error: "invalid_grant" });
  });

  it("maps Hevy outages and rate limits to 502", async () => {
    for (const status of [429, 500, 503]) {
      const res = await handle(post("/refresh", JSON.stringify({ refresh_token: "t" })), env, mockFetch(status, "") as unknown as typeof fetch);
      expect(res.status).toBe(502);
    }
  });

  it("requires a JSON content type (so browsers need a preflight we never answer)", async () => {
    const f = mockFetch(200, tokenReply);
    const res = await handle(post("/refresh", "refresh_token=x", "application/x-www-form-urlencoded"), env, f as unknown as typeof fetch);
    expect(res.status).toBe(415);
    expect(f).not.toHaveBeenCalled();
  });

  it.each([
    ["not json", "nope"],
    ["no token", "{}"],
    ["non-string token", '{"refresh_token": 5}'],
    ["empty token", '{"refresh_token": ""}'],
  ])("rejects bad bodies (%s)", async (_n, body) => {
    const f = mockFetch(200, tokenReply);
    const res = await handle(post("/refresh", body), env, f as unknown as typeof fetch);
    expect(res.status).toBe(400);
    expect(f).not.toHaveBeenCalled();
  });

  it("rejects oversized bodies", async () => {
    const f = mockFetch(200, tokenReply);
    const res = await handle(post("/refresh", JSON.stringify({ refresh_token: "x".repeat(20000) })), env, f as unknown as typeof fetch);
    expect(res.status).toBe(413);
    expect(f).not.toHaveBeenCalled();
  });

  it.each(["GET", "PUT", "DELETE", "OPTIONS"])("refuses %s and answers no CORS preflight", async (method) => {
    const res = await handle(new Request("https://auth.example.test/refresh", { method }), env, mockFetch(200, tokenReply) as unknown as typeof fetch);
    expect(res.status).toBe(405);
    expect(res.headers.get("allow")).toBe("POST");
    expect(res.headers.get("access-control-allow-origin")).toBeNull();
    expect(res.headers.get("access-control-allow-methods")).toBeNull();
  });

  it("does not follow redirects from the token endpoint", async () => {
    const f = mockFetch(200, tokenReply);
    await handle(post("/refresh", JSON.stringify({ refresh_token: "t" })), env, f as unknown as typeof fetch);
    expect(f.mock.calls[0]![1]!.redirect).toBe("error");
  });
});

describe("misc", () => {
  it("is not configured without the secret", async () => {
    const f = mockFetch(200, tokenReply);
    const res = await handle(post("/refresh", JSON.stringify({ refresh_token: "t" })), { ...env, HEVY_CLIENT_SECRET: "" }, f as unknown as typeof fetch);
    expect(res.status).toBe(500);
    expect(f).not.toHaveBeenCalled();
  });

  it("404s everything else", async () => {
    for (const p of ["/", "/token", "/callback/x", "/.env"]) {
      expect((await handle(get(p), env, mockFetch(200, {}) as unknown as typeof fetch)).status).toBe(404);
    }
  });

  it("never logs", async () => {
    const spies = (["log", "info", "warn", "error", "debug"] as const).map((m) => vi.spyOn(console, m));
    const f = mockFetch(200, tokenReply);
    await handle(get(`/callback?code=c&state=${STATE}`), env, f as unknown as typeof fetch);
    await handle(post("/refresh", JSON.stringify({ refresh_token: "t" })), env, f as unknown as typeof fetch);
    for (const s of spies) expect(s).not.toHaveBeenCalled();
  });
});
