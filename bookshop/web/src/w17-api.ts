// The generated client (w17ctl codegen writes it into ../api/), over the
// page's own origin: the API is on the same host under /api, so there is no
// CORS, and webSession keeps the session in the gateway's HttpOnly cookie.
import { Client } from '../api/index';

export const client = new Client({ baseUrl: '', webSession: true });
