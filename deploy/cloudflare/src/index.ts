import { Container, switchPort } from '@cloudflare/containers';

export interface Env {
  DETUR: DurableObjectNamespace<DeturContainer>;
  DOMAIN: string;
  PORTAL_HOST: string;
  R2_ENDPOINT: string;
  R2_BUCKET: string;
  LOGOUT_URL?: string;
  ADMIN_PASSWORD?: string;
  LITESTREAM_ACCESS_KEY_ID: string;
  LITESTREAM_SECRET_ACCESS_KEY: string;
}

export class DeturContainer extends Container<Env> {
  defaultPort = 8080;
  requiredPorts = [8080, 8081];
  sleepAfter = '15m';

  constructor(ctx: DurableObjectState, env: Env) {
    super(ctx, env);
    this.envVars = {
      DOMAIN: env.DOMAIN,
      PORTAL_HOSTS: env.PORTAL_HOST,
      TRUST_PROXY: '1',
      ...(env.LOGOUT_URL ? { LOGOUT_URL: env.LOGOUT_URL } : {}),
      ...(env.ADMIN_PASSWORD ? { ADMIN_PASSWORD: env.ADMIN_PASSWORD } : {}),
      R2_ENDPOINT: env.R2_ENDPOINT,
      R2_BUCKET: env.R2_BUCKET,
      LITESTREAM_ACCESS_KEY_ID: env.LITESTREAM_ACCESS_KEY_ID,
      LITESTREAM_SECRET_ACCESS_KEY: env.LITESTREAM_SECRET_ACCESS_KEY,
    };
  }
}

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    const container = env.DETUR.get(env.DETUR.idFromName('singleton'));
    const headers = new Headers(request.headers);
    const ip = request.headers.get('CF-Connecting-IP');
    if (ip) headers.set('X-Forwarded-For', ip);
    const req = new Request(request, { headers });
    const host = new URL(request.url).hostname;
    if (host === env.PORTAL_HOST) {
      return container.fetch(switchPort(req, 8081));
    }
    return container.fetch(req);
  },

  async scheduled(_event: ScheduledEvent, env: Env): Promise<void> {
    const container = env.DETUR.get(env.DETUR.idFromName('singleton'));
    await container.fetch(new Request('http://internal/health'));
  },
};
