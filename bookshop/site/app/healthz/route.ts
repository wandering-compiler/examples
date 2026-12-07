// The deploy's health check (infra.yaml frontend preset: GET /healthz).
export const dynamic = 'force-dynamic';

export function GET() {
  return new Response('ok', { headers: { 'content-type': 'text/plain' } });
}
