// Auth worker for terraform-provider-hevy.
//
// Holds the Hevy OAuth client secret (a Worker secret) so that neither the
// provider nor hevy-login ever sees it. Stateless: it stores nothing, logs
// nothing, and every token it handles is only passed through.
//
//   GET  /callback  Hevy redirects the browser here with ?code&state. The
//                   code is exchanged for tokens, and a one-shot page POSTs
//                   them to http://127.0.0.1:<port>/ (the hevy-login
//                   listener; the port is carried in `state`).
//   POST /refresh   {"refresh_token": "..."} -> new tokens (provider).

export interface Env {
  HEVY_CLIENT_ID: string;
  HEVY_CLIENT_SECRET: string;
}

export const TOKEN_URL = "https://hevy.com/api/token";

type Fetch = typeof fetch;

// state = <nonce>.<port>; hevy-login makes it, Hevy returns it unchanged.
const STATE_RE = /^([A-Za-z0-9_-]{16,128})\.(\d{1,5})$/;
const MAX_BODY = 8 * 1024;
const ERROR_CODE_RE = /^[a-z0-9_-]{1,64}$/;

export default {
  fetch(request: Request, env: Env): Promise<Response> {
    return handle(request, env, fetch);
  },
};

export async function handle(request: Request, env: Env, doFetch: Fetch): Promise<Response> {
  const url = new URL(request.url);
  switch (url.pathname) {
    case "/callback":
      if (request.method !== "GET") return methodNotAllowed("GET");
      return callback(url, env, doFetch);
    case "/refresh":
      if (request.method !== "POST") return methodNotAllowed("POST");
      return refresh(request, env, doFetch);
    default:
      return json(404, { error: "not_found" });
  }
}

// ---- /callback ----------------------------------------------------------

async function callback(url: URL, env: Env, doFetch: Fetch): Promise<Response> {
  const target = parseState(url.searchParams.get("state"));
  if (!target) {
    // Without a valid state there is nowhere safe to send anything.
    return page(400, "Sign-in cannot continue", "This sign-in link is invalid. Run hevy-login again.");
  }
  if (!configured(env)) return handoff(target, { error: "not_configured" });

  const err = url.searchParams.get("error");
  if (err !== null) {
    return handoff(target, { error: ERROR_CODE_RE.test(err) ? err : "access_denied" });
  }
  const code = url.searchParams.get("code");
  if (!code || code.length > 2048) return handoff(target, { error: "invalid_request" });

  const tokens = await exchange(doFetch, env, { grant_type: "authorization_code", code });
  if (!tokens.ok) return handoff(target, { error: "token_exchange_failed" });
  const t = tokens.body;
  return handoff(target, {
    access_token: t.access_token,
    refresh_token: t.refresh_token,
    expires_in: String(t.expires_in ?? ""),
    user_id: str(t.user_id),
    username: str(t.username),
  });
}

function parseState(state: string | null): { state: string; port: number } | null {
  const m = state ? STATE_RE.exec(state) : null;
  if (!m) return null;
  const port = Number(m[2]);
  // Unprivileged ports only: never a well-known service.
  if (!Number.isInteger(port) || port < 1024 || port > 65535) return null;
  return { state: state as string, port };
}

// handoff returns the one-shot page that POSTs fields to the hevy-login
// listener. The target is always http://127.0.0.1:<port>/: the host is a
// constant, only the port comes from the request. Tokens never go in a URL.
function handoff(target: { state: string; port: number }, fields: Record<string, string>): Response {
  const action = `http://127.0.0.1:${target.port}/`;
  const nonce = randomNonce();
  const inputs = Object.entries({ state: target.state, ...fields })
    .map(([k, v]) => `<input type="hidden" name="${esc(k)}" value="${esc(v)}">`)
    .join("");
  const failed = "error" in fields;
  const msg = failed
    ? "Sign-in failed. Go back to the terminal."
    : "Almost done. Handing your sign-in to hevy-login on this computer...";
  const body =
    `<form id="f" method="post" action="${action}">${inputs}` +
    `<noscript><button type="submit">Continue to hevy-login</button></noscript></form>` +
    `<p>${esc(msg)}</p>` +
    `<script nonce="${nonce}">history.replaceState(null,"","/");document.getElementById("f").submit();</script>`;
  return html(200, "hevy-login", body, {
    // Only the form POST to the loopback listener is allowed out of this page.
    "content-security-policy":
      `default-src 'none'; script-src 'nonce-${nonce}'; style-src 'nonce-${nonce}'; ` +
      `form-action ${action}; frame-ancestors 'none'; base-uri 'none'`,
    nonce,
  });
}

// ---- /refresh -----------------------------------------------------------

async function refresh(request: Request, env: Env, doFetch: Fetch): Promise<Response> {
  if (!configured(env)) return json(500, { error: "not_configured" });
  // Requiring JSON means a browser cannot send this cross-site without a
  // CORS preflight, and this worker never answers preflights.
  if (!(request.headers.get("content-type") ?? "").toLowerCase().startsWith("application/json")) {
    return json(415, { error: "unsupported_media_type" });
  }
  const text = await readLimited(request, MAX_BODY);
  if (text === null) return json(413, { error: "too_large" });
  let rt: unknown;
  try {
    rt = (JSON.parse(text) as { refresh_token?: unknown }).refresh_token;
  } catch {
    return json(400, { error: "invalid_request" });
  }
  if (typeof rt !== "string" || rt.length === 0 || rt.length > 4096) {
    return json(400, { error: "invalid_request" });
  }
  const r = await exchange(doFetch, env, { grant_type: "refresh_token", refresh_token: rt });
  if (!r.ok) {
    // Hevy's 4xx means the refresh token is dead (single use, or revoked).
    return r.status >= 400 && r.status < 500 && r.status !== 429
      ? json(400, { error: "invalid_grant" })
      : json(502, { error: "upstream_error" });
  }
  return json(200, {
    access_token: r.body.access_token,
    refresh_token: r.body.refresh_token,
    expires_in: r.body.expires_in ?? 3600,
    token_type: "Bearer",
  });
}

// ---- Hevy token endpoint ------------------------------------------------

interface TokenBody {
  access_token: string;
  refresh_token: string;
  expires_in?: number;
  user_id?: unknown;
  username?: unknown;
}

type Exchange = { ok: true; body: TokenBody } | { ok: false; status: number };

async function exchange(doFetch: Fetch, env: Env, params: Record<string, string>): Promise<Exchange> {
  const form = new URLSearchParams({
    ...params,
    client_id: env.HEVY_CLIENT_ID,
    client_secret: env.HEVY_CLIENT_SECRET,
  });
  let res: Response;
  try {
    res = await doFetch(TOKEN_URL, {
      method: "POST",
      headers: { "content-type": "application/x-www-form-urlencoded", accept: "application/json" },
      body: form.toString(),
      redirect: "error",
    });
  } catch {
    return { ok: false, status: 502 };
  }
  if (!res.ok) return { ok: false, status: res.status };
  let body: Partial<TokenBody>;
  try {
    body = (await res.json()) as Partial<TokenBody>;
  } catch {
    return { ok: false, status: 502 };
  }
  if (typeof body.access_token !== "string" || typeof body.refresh_token !== "string" || !body.access_token || !body.refresh_token) {
    return { ok: false, status: 502 };
  }
  const expires = typeof body.expires_in === "number" && body.expires_in > 0 ? body.expires_in : undefined;
  return { ok: true, body: { ...(body as TokenBody), expires_in: expires } };
}

// ---- helpers ------------------------------------------------------------

function configured(env: Env): boolean {
  return Boolean(env.HEVY_CLIENT_ID) && Boolean(env.HEVY_CLIENT_SECRET);
}

function str(v: unknown): string {
  return typeof v === "string" ? v.slice(0, 256) : "";
}

async function readLimited(request: Request, max: number): Promise<string | null> {
  const declared = Number(request.headers.get("content-length") ?? "0");
  if (declared > max) return null;
  const text = await request.text();
  return new TextEncoder().encode(text).length > max ? null : text;
}

function randomNonce(): string {
  const b = new Uint8Array(16);
  crypto.getRandomValues(b);
  return btoa(String.fromCharCode(...b)).replace(/[^A-Za-z0-9]/g, "");
}

function esc(s: string): string {
  return s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
}

const BASE_HEADERS: Record<string, string> = {
  "cache-control": "no-store",
  "referrer-policy": "no-referrer",
  "x-content-type-options": "nosniff",
};

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { ...BASE_HEADERS, "content-type": "application/json" },
  });
}

function methodNotAllowed(allow: string): Response {
  return new Response(JSON.stringify({ error: "method_not_allowed" }), {
    status: 405,
    headers: { ...BASE_HEADERS, "content-type": "application/json", allow },
  });
}

function html(status: number, title: string, body: string, extra: Record<string, string> = {}): Response {
  const { nonce, ...headers } = extra;
  const style = nonce
    ? `<style nonce="${nonce}">body{font:16px system-ui;margin:3em}</style>`
    : "<style>body{font:16px system-ui;margin:3em}</style>";
  return new Response(
    `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="robots" content="noindex">` +
      `<title>${esc(title)}</title>${style}<body>${body}</body></html>`,
    {
      status,
      headers: {
        ...BASE_HEADERS,
        "content-type": "text/html; charset=utf-8",
        "x-frame-options": "DENY",
        "content-security-policy": "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'",
        ...headers,
      },
    },
  );
}

function page(status: number, title: string, message: string): Response {
  return html(status, title, `<h1>${esc(title)}</h1><p>${esc(message)}</p>`);
}
