# business-ts

One domain whose storage tier is generated and whose **business tier is
written in TypeScript**. Codegen writes no TypeScript: it writes the tier's
manifest (`w17/services/notes-business/w17-business.json`) and the compiled
protos (`descriptors.binpb`), and the [TypeScript business SDK](https://github.com/wandering-compiler/sdk/tree/main/ts/business)
(`@w17/business`) builds the gRPC services from them at boot. The only code
in the project is `business/notes/w17.ts`, run by Node 24 as it is (type
stripping, no build step).

```yaml
# w17/lock.yaml
generated_code:
  business_bundles:
    - domain: notes
      language: typescript
      register: business/notes
```

which is what `w17ctl target business add --domain notes --language typescript
--register business/notes` writes.

It is [`business-python`](../business-python) with the business tier ported
to TypeScript: the same protos, the same suite.

## What it shows

- **Notes** on Postgres (`proto/domains/notes/board/`): a `Note` model, a
  create mutation and a paged list query, all generated.
- **The TypeScript business tier** (`NotesService`, `business/notes/w17.ts`):
  - `CreateNote` writes through the storage mutation and carries
    `(w17.event_emit)`: the SDK publishes `NoteCreated` on NATS after the
    method returns.
  - `CreateNoteInTx` runs `CreateNote` inside a distributed transaction
    (`distx.run`), composed through the served service
    (`registry.self(...)`) so its event waits for the commit. A title
    starting with `rollback:` makes it fail after the write: the transaction
    rolls back, the note is gone and no event is published. On commit, an
    `onCommit` hook records a `committed` mark.
  - The rollback refusal is a translatable sentence: `userError` with a msgid (the
    English source, a constant) and the batch as a placeholder value
    (`{ params: { batch } }`). The SDK translates it into the caller's language
    (`w17-language`, which the surface's `default_language` fills from
    `Accept-Language`) from the domain's catalogs, which the tier's image
    bakes. `w17ctl codegen` runs the SDK's extractor (`w17-business extract`) on this
    machine, in a container, and adds the sentence to
    `w17/languages/notes/*.po`; `cs.po` translates it.
  - `ListNotes` serves a paged REST endpoint: it calls the storage query with
    `paging.forward(ctx)` and copies the query's `w17.Paging`. It knows
    nothing of how storage sorts the page: storage reports where the page
    ends, the SDK relays it, and the gateway builds the next and previous
    cursor from it.
- **A subscriber in the same TypeScript tier** (`NotesEvents.OnNoteCreated`,
  `subscribers.proto`): the generated eventbus runner delivers every
  `NoteCreated` to it; it records a `delivered` mark and publishes
  `NoteDelivered`.
- **The business companion** (`w17/services/notes-business-companion/`,
  generated): what a Go tier runs in-process — the egress clients of
  `proto/clients/` and the upload file stores — served over gRPC to the
  TypeScript tier by the same Go code. Its own container here; folded into the
  domain's binary when the domain is composed.
  - `Quote` calls the third-party Quotes API through the generated egress
    client `proto/clients/quotes` (`clients.egress("quotes")`). The
    companion makes the HTTP request with the credential from
    `W17_EGRESS_QUOTES_DSN` and codes the API's errors for the caller: an
    unknown quote is `NOT_FOUND`. `quotestub/` stands in for the API in
    `compose.yaml`.
  - `ExportNote` renders a note as a text file, puts it on its own
    store `notes-exports` (`clients.objectAlias("notes-exports:note-exports")`, the
    placement of the `writer: WRITER_BUSINESS` field `NoteExport.file`) and
    records the handle through a storage mutation. The gateway serves it
    back through the `/files` download route. Gateway and companion are
    separate containers, so the generated composes mount one volume,
    `w17-store-notes-exports`, into both: one store, one volume.
- **REST** for all of it (`proto/domains/notes/rest.proto`), without
  authentication.

## The business package

`business/notes/` is an ordinary Node package:

- `package.json` has `"type": "module"` and no `@w17/business` dependency:
  the image builds the SDK and installs it where `import … from
  "@w17/business"` resolves. Leave it out of `package.json`. For editor
  types, the only safe entry is a `file:` link to a local checkout,
  `"devDependencies": { "@w17/business": "file:../path/to/sdk/ts/business" }`;
  a registry version spec breaks the image build, under `devDependencies`
  too, because npm resolves it on the npm registry, where the SDK is not
  published. A dependency of your own goes under
  `dependencies` as usual (commit the `package-lock.json`).
- `tsconfig.json` holds the code to what Node can run without compiling:
  `erasableSyntaxOnly` (no `enum`, no `namespace`, no constructor parameter
  properties), `verbatimModuleSyntax` (type-only imports through `import
  type`) and `allowImportingTsExtensions` (relative imports end in `.ts`).
- Messages are protobuf-es v2 messages built from the descriptor set:
  `registry.pool.message("pkg.Name")({ ... })`, camelCase field names
  (`note_id` → `noteId`), 64-bit integers as `bigint`.

## The end-to-end suite

`w17/e2e/notes/tests/rest/` asserts, over REST against the running stack:

| case | what |
|---|---|
| `0010` | a note written by the TypeScript tier; `note.created` and the subscriber's `note.delivered` both arrive on `/w17-events` |
| `0020`, `0042`, `0052`, `0054` | the committed write in a transaction exists, `onCommit` ran once after the commit, and the event held for the commit was delivered |
| `0022`, `0024` | the rolled-back write is refused, no `note.created` arrives, and the batch it wrote into is empty |
| `0023` | the same refusal asked in Czech (`Accept-Language: cs`): the sentence comes back translated, its `{batch}` filled |
| `0030` → `0032` → `0034` | page 1, page 2 and back to page 1 of `ListNotes`, through the TypeScript tier |
| `0040`, `0050`, `0060` | the note is stored, the subscriber marked it exactly once, the storage query pages the same |
| `0070` → `0072` | `ExportNote` stores a file through the companion; downloaded through the gateway, it holds the bytes the TypeScript tier rendered |
| `0080`, `0082` | a quote from the Quotes stand-in through the egress client; an unknown one is a 404 |

## Running it

```sh
w17ctl login            # once
w17ctl codegen          # generate the services, the manifest and the descriptor set
w17ctl test             # bring the stack up, run the e2e suite, tear it down
```

The business image builds the TypeScript business SDK from the sdk
repository at the tag `ts/<sdk_version>` (the lock's `sdk_version`), packs it
and installs it. Generated against a wandering-compiler checkout
(`W17_WANDERING_COMPILER_PATH`), it builds the checkout's `sdk/ts/business`
instead.
