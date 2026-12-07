import { client } from './w17-api';

// web: the bookshop's static frontend. The gateway of catalog-api serves it,
// so it calls the API on its own origin (/api/v1/...): browsing is public.
const app = document.querySelector<HTMLDivElement>('#app')!;
const session = client.newSession();

function escapeHtml(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]!);
}

async function books() {
  const resp = await session.books.list({ limit: 50 });
  app.innerHTML = `<h1>Books</h1><ul id="books">${resp.books
    .map((b) => `<li>${escapeHtml(b.title)} <small>${escapeHtml(b.isbn)}</small></li>`)
    .join('')}</ul>`;
}

books().catch((e: unknown) => {
  app.innerHTML = `<p style="color: crimson">${escapeHtml(e instanceof Error ? e.message : String(e))}</p>`;
});
