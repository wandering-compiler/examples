// The browser calls the API on this app's own origin (/api/...), which
// app/api/[...path]/route.ts forwards to the gateway. Call it from a
// client component with the generated client:
//
//   'use client';
//   import { Client } from '../api/index';
//   const client = new Client({ baseUrl: '', webSession: true });
//
// A server component renders what an anonymous caller sees: the signed-in
// person's session is bound to a key only their browser holds.
import { Flow } from './flow';

export default function Page() {
  return (
    <main>
      <h1>site</h1>
      <p>Served by its own server, with its API on the same origin.</p>
      <Flow />
    </main>
  );
}
