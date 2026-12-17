// site: the bookshop's Next frontend (serve: node). Its server renders this
// page; the list is fetched in the browser through this app's own /api.
import { Books } from './books';

export default function Page() {
  return (
    <main>
      <h1>Books</h1>
      <Books />
    </main>
  );
}
