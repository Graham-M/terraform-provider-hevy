# auth-worker

A tiny Cloudflare Worker that holds your Hevy OAuth app's **client secret**, so
that neither the Terraform provider nor `hevy-login` ever has it. It is
stateless (stores nothing, logs nothing, `[observability]` is off) and has two
endpoints:

| Endpoint | Used by | What it does |
|---|---|---|
| `GET /callback?code=...&state=...` | your browser, redirected by Hevy | Exchanges the code for tokens at `https://hevy.com/api/token`, then returns a one-shot page that POSTs the tokens to the `hevy-login` listener on `http://127.0.0.1:<port>/` (the port is carried in `state`). Tokens never appear in a URL. |
| `POST /refresh` | the provider | `{"refresh_token": "..."}` in, `{access_token, refresh_token, expires_in, token_type}` out. |

There is no CORS, no cookie and no storage. `/refresh` only accepts
`application/json`, so a web page cannot call it cross-site. The worker never
posts tokens anywhere except `127.0.0.1` on a port above 1023.

## Deploy (you do this once; nothing here deploys itself)

1. Create a Hevy OAuth app at <https://developers.hevy.com/apps>. Scopes:
   `read-profile`, `modify-routine`, `modify-exercise`, `read-workout`,
   `modify-body-measurement` (each `modify-*` scope includes its `read-*`).
   Keep the client secret to yourself.
2. Put your **public** client ID in `wrangler.toml` (`HEVY_CLIENT_ID`).
3. Deploy, then set the secret (it is typed at a prompt, never in a file):

   ```sh
   cd auth-worker
   npm ci
   npx wrangler deploy
   npx wrangler secret put HEVY_CLIENT_SECRET
   ```

4. Register the redirect URI in your Hevy app: exactly
   `https://<your-worker-host>/callback` (Hevy matches it exactly and takes
   https URLs only; `http://localhost` is allowed for development).
5. Sign in:

   ```sh
   export HEVY_CLIENT_ID=<public client id>
   export HEVY_AUTH_URL=https://<your-worker-host>
   go run ./cmd/hevy-login
   ```

   and point the provider at the same worker (`auth_url` / `HEVY_AUTH_URL`).

Hevy apps work for 10 accounts without review; see the
[Hevy docs](https://developers.hevy.com/authentication).

## Develop

Tests mock `fetch`; they never contact Hevy.

```sh
npm ci
npm run typecheck
npm test
```

The repository's CI runs them in a pinned `node` image. The Worker needs no
runtime dependencies; `wrangler`, `typescript` and `vitest` are dev-only.
