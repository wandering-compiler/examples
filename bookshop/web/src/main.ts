import { client } from './w17-api';
import { VERSION } from './version';

// web: the static frontend the gateway of app-api serves, on the API's own
// origin. With ?flow=1 the page signs a new person up and in — the session
// bound to this browser's key (DPoP) and kept in the gateway's HttpOnly
// cookie — and asks the API who it is (run.sh reads #result).
document.querySelector<HTMLDivElement>('#app')!.innerHTML =
  `<h1>web</h1><p id="version">${VERSION}</p><p id="result">idle</p>`;

async function flow(): Promise<string> {
  const session = client.newSession();
  const email = `web-${Date.now()}-${Math.random().toString(36).slice(2, 8)}@example.com`;
  const password = 'Correct-Horse-Battery-9';
  await session.auth.signUp({ email, password });
  const signedIn = await session.auth.signIn({ email, password });
  client.bearerLogin(signedIn.token);
  const me = await session.auth.whoAmI();
  if (me.userId !== signedIn.userId) throw new Error(`whoami is ${me.userId}, signed in as ${signedIn.userId}`);
  return me.userId;
}

if (new URLSearchParams(location.search).has('flow')) {
  const out = document.querySelector('#result')!;
  out.textContent = 'running';
  flow().then(
    (id) => { out.textContent = `ok:${id}`; },
    (e: unknown) => { out.textContent = `error:${e instanceof Error ? e.message : String(e)}`; },
  );
}
