'use client';

import { useEffect, useState } from 'react';
import { Client } from '../api/index';

// The browser calls the API on this app's own origin; app/api/[...path]
// forwards it to the gateway (the generated proxy). Browsing is public.
type Row = { id: string; title: string; isbn: string };

export function Books() {
  const [rows, setRows] = useState<Row[] | null>(null);
  const [error, setError] = useState('');
  useEffect(() => {
    const client = new Client({ baseUrl: '', webSession: true });
    const session = client.newSession();
    session.books
      .list({ limit: 50 })
      .then((resp) => setRows(resp.books.map((b) => ({ id: b.id, title: b.title, isbn: b.isbn }))))
      .catch((e: unknown) => setError(e instanceof Error ? e.message : String(e)));
    return () => session.dispose();
  }, []);
  if (error) return <p style={{ color: 'crimson' }}>{error}</p>;
  if (rows === null) return <p>Loading…</p>;
  return (
    <ul id="books">
      {rows.map((b) => (
        <li key={b.id}>
          {b.title} <small>{b.isbn}</small>
        </li>
      ))}
    </ul>
  );
}
