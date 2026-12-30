# w17 examples

Example projects built with [w17](https://github.com/wandering-compiler/w17ctl),
its [SDK](https://github.com/wandering-compiler/sdk) and its
[plugins](https://github.com/wandering-compiler/plugins). Each directory is a
complete w17 project: you write the protos (and any business logic), w17
generates the services, the database migrations, the API and the end-to-end
tests.

| example | what it shows |
|---|---|
| [`bookshop`](bookshop) | a catalog of authors and books behind a REST API; sign-up and sign-in with the `auth` plugin, public reads, validation and unique constraints, an end-to-end suite |
| [`assistant`](assistant) | notes and an assistant that answers questions about them with the `agent` plugin: a hand-written service over it, a tool the model calls, streaming, usage recording and limits, a TLS stand-in for the provider, an end-to-end suite and a live suite |
| [`billing`](billing) | card payments and a prepaid credit wallet with the `payment` plugin, the provider's signed webhooks, a stand-in for the Stripe API, an end-to-end suite and a live suite against the running stack |
| [`jobs`](jobs) | jobs on a pool of workers with the `cluster` plugin: a relay built from the plugin, two workers on its worker library, pinned identities set up before start, a hand-written service that places each job and calls the worker with a single-use ticket, an end-to-end suite and a live suite |
| [`databases`](databases) | one project on Postgres, MySQL and SQLite: hstore, ltree and PostGIS columns, MySQL and SQLite column types, and the same DQL queries compiled for each database; an end-to-end suite against the Postgres domain |
| [`single-binary`](single-binary) | all five components of a domain built into one binary: REST, a hand-written business tier, events on NATS, uploads and an admin with the `auth` plugin's login; an end-to-end suite and a live suite |
| [`business-python`](business-python) | a business tier written in Python on the Python business SDK, over a generated storage tier: an event and its subscriber, a transaction's commit and rollback, `on_commit`, a list paged through the Python tier, and an egress client and file storage served by the business companion; an end-to-end suite |
| [`business-ts`](business-ts) | the same business tier written in TypeScript on the TypeScript business SDK (Node 24, no build step): an event and its subscriber, a transaction's commit and rollback, `onCommit`, a list paged through the TypeScript tier, and an egress client and file storage served by the business companion; an end-to-end suite |
| [`business-rs`](business-rs) | the same business tier written in Rust on the Rust business SDK (tonic, stubs compiled by `build.rs` from the generated descriptor set): an event and its subscriber, a transaction's commit and rollback, `on_commit`, a list paged through the Rust tier, and an egress client and file storage served by the business companion; an end-to-end suite |
| [`rpc-cli`](rpc-cli) | a public gRPC surface, curated from picked methods, with reflection and a second service name, and two generated command-line binaries, one dialing the backend and one only the public surface; a live suite |
| [`reference`](reference) | the widest one: two domains on Postgres and Redis, REST with cursor paging, uploads and streams, an MCP server, an admin with an ACL, events on NATS, a hand-written business tier and a capability link; an end-to-end suite of a few hundred cases |

## Running an example

You need Docker, [`w17ctl`](https://github.com/wandering-compiler/w17ctl#install)
and an account on the w17 console (it is invitation-only: the invitation gives
you an organization of your own).

Each example's lock (`w17/lock.yaml`) names the project and the organization it
is registered in — w17's own. To run one, register a copy of it in YOUR
organization first:

```sh
cp -r bookshop ~/bookshop && cd ~/bookshop
w17ctl login                                 # once
w17ctl project register --org <your-org>     # repoints the copy's lock at a new project of yours
w17ctl codegen                               # generate the services from the protos
w17ctl test                                  # bring the stack up, run the e2e suite, tear it down
```

`project register` rewrites only the copy's lock; the protos, the hand-written
code and the e2e cases stay as they are. To start a project of your own instead,
run `w17ctl init` in an empty directory and take what you need from here.

Generated code (`w17/services`, `w17/stubs`, `w17/specs`, …) is not committed —
`w17ctl codegen` writes it. What is committed is what you would write yourself:
the protos under `proto/`, hand-written code under `srcgo/`, the e2e cases under
`w17/e2e/`, and the lock (`w17/lock.yaml`).

## These examples are also the adoption test

The examples pin released versions of the SDK and the plugins. The SDK and the
plugins repositories run them, on every pull request, against the change under
review — so a change that breaks a project built on it fails before it is
merged. Each example runs in a job of its own, and an example with a live suite
(`livetest/run.sh`) runs it on the same stack as its end-to-end suite. A live
suite proves a device key (DPoP) on every sign-up and, when the gateway binds
the token to that key, sends it with proofs by the key — as a Bearer token
otherwise — so it runs against an auth plugin that binds devices and one that
does not (`livetest/device/`). The reusable workflow is
[`.github/workflows/adoption.yml`](.github/workflows/adoption.yml):

```yaml
jobs:
  adoption:
    uses: wandering-compiler/examples/.github/workflows/adoption.yml@main
    with:
      sdk_ref: ${{ github.event.pull_request.head.sha }}   # or plugins_ref
    secrets: inherit
```

Every night the examples also run against the `main` branches of both.

## No internal references

`scripts/check-leaks.sh` (CI, every push) refuses an internal reference: a
private host, a ticket, a project's name. Its patterns are a CI secret, so a
fork's pull request fails it and a maintainer checks it. Maintainers with the
platform's checkout beside this one enable the same check before a push, which
also shows the text: `git config core.hooksPath .githooks`.
