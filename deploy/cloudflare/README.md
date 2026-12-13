# Deploy: Cloudflare Containers + R2

Runs the release detur Docker image on one Cloudflare Container (`max_instances: 1`): Litestream streams SQLite WAL to R2 every second, and a Worker splits `:8080` (public) and `:8081` (portal).

## Files

| File | Purpose |
|---|---|
| [Dockerfile](Dockerfile) | Adds `litestream` to `ghcr.io/anh-ld/detur` |
| [litestream.yml](litestream.yml) | Replicates `/data/detur.db` to R2 (`1s` sync) |
| [entrypoint.sh](entrypoint.sh) | Restores DB from R2 if missing, then runs detur |
| [wrangler.jsonc](wrangler.jsonc) | Container (`max_instances: 1`), DO binding, Cron, `vars` |
| [src/index.ts](src/index.ts) | Routes `PORTAL_HOST` → `:8081`, others → `:8080`, forwards client IP |
| [package.json](package.json) | Pinned `@cloudflare/containers` and `wrangler` |

## Deploy

1. **Create R2 bucket and S3 token** (Object Read & Write):

   ```sh
   npx wrangler r2 bucket create detur-data
   ```

2. **Edit [wrangler.jsonc](wrangler.jsonc)**: set `DOMAIN`, `PORTAL_HOST`, `R2_ENDPOINT`, `R2_BUCKET`, and attach custom domains/routes for both hosts.

3. **Install deps and push secrets**:

   ```sh
   bun install   # or npm install
   npx wrangler secret put LITESTREAM_ACCESS_KEY_ID
   npx wrangler secret put LITESTREAM_SECRET_ACCESS_KEY
   npx wrangler secret put ADMIN_PASSWORD
   ```

4. **Deploy**:

   ```sh
   bun run deploy   # or npm run deploy
   ```

## Caveats

- **Single instance only:** keep `max_instances: 1`. Two writers corrupt the R2 replica.
- **Cold start:** waking a slept container restores `detur.db` from R2 (~1–3s).
- **Idle background jobs:** hourly purge and 15s webhooks pause when asleep. Lower `crons` to `*/5 * * * *` or raise `sleepAfter` in [src/index.ts](src/index.ts) if webhooks must fire while idle.
