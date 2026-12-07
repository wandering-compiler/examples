// Refuse to start without the gateway's address: every /api call would fail.
export async function register() {
  if (process.env.NEXT_RUNTIME === 'nodejs') {
    const { assertProxyConfigured } = await import('./api/server/proxy');
    assertProxyConfigured();
  }
}
