# rpc-cli

One domain, `ops`, with jobs on Postgres and two surfaces besides the usual
ones: a public gRPC API (`(w17.rpc_api)`) and a generated command-line tool
(`(w17.cli_api)`).

## The public gRPC surface

`proto/domains/ops/rpc.proto` declares it. The gateway serves it on :8082,
beside REST on :8080, under public service names of its own:

| Public service | Method | Picked by |
|---|---|---|
| `JobRead` | `GetJob`, `ListJobs` | the `JobRead` group in `rpc.proto` (`refs`) |
| `JobAdmin` | `CreateJob` | `(w17.rpc)` and `(w17.rpc_service) = "JobAdmin"` on the method |
| `JobMutation` | `CancelJob` | `(w17.rpc)` on the method |
| — | `CountJobs` | nothing |

- The surface is the methods picked, not whole services: `CountJobs` is on
  the same backend service as `GetJob` and is not served.
- `CreateJob` and `CancelJob` are on one backend service, `JobMutation`.
  `(w17.rpc_service)` moves `CreateJob` to `JobAdmin`; `CancelJob` keeps
  the backend's name.
- The generated contract is `proto/domains/ops/w17.lock.rpc.proto`
  (package `w17lock.ops.rpc`). `public_fqn` gives `JobRead` a second name,
  `acme.ops.v1.JobRead`, for clients built from a contract published under
  another package.
- `reflection: true` lets grpcurl and similar tools list and call the
  surface without the contract.

## The CLI

`proto/domains/ops/cli.proto` declares it, and `(w17.cli)` on a method
gives it a command (`job get <job_id>`, `job list`, …). Two binaries come
out of it:

- **`ops-gateway-cli`** (`w17/services/ops-gateway/cmd/`) dials the backend
  services directly, like the gateway does, and has every command.
- **`ops-gateway-ctl`** (`w17/services/ops-ctl/`, a module of its own that
  imports none of the project's code) connects only through the public gRPC
  surface, so it has only the commands whose methods are on it. `job count`
  (`CountJobs`) is not among them.

`job count` also has a **schedule** (`schedule: { cron: "0 6 * * *" timezone:
"Europe/Prague" }`): every deployment of the project runs it at 06:00 Prague
time, once for the environment whatever the replica count, as a job of the
`ops-gateway` image (`w17/services/ops-gateway/src/cli/schedule.json` names
the command). Each call of the run carries the scheduled-run principal (no
user; `principal.Scheduled(ctx)` in a handler), and the run writes a started
and a finished line naming one trace. Nothing runs on a timer under `w17ctl
stack up`; the e2e suite runs it as the job does
(`w17/e2e/ops/tests/schedule/`): `/server cli --each-organization --timeout
24h0m0s job count` in a one-off container of the `ops-gateway` image, and
checks the run's record. By hand, on a running stack:
`docker compose run --rm --no-deps ops-gateway cli --each-organization --timeout 24h0m0s job count`.

```sh
OPS_GATEWAY_GATEWAY_ADDR=localhost:8082 go run ./w17/services/ops-ctl/cmd/ops-gateway-ctl job get 710001
```

## Tests

The generated e2e suite (`w17/e2e/ops/tests/`, `e2e: true` in the lock) runs
against the rows of `fixtures/ops/test.json` (seeded by the step in
`compose.rpc-cli.yaml`):

- `tests/rpc/` calls every method of the public gRPC surface under its
  public service (`JobAdmin/CreateJob`, `JobMutation/CancelJob`,
  `JobRead/GetJob`, `JobRead/ListJobs`), a miss included;
- `tests/cli/` runs every command of `ops-gateway`'s CLI as the image runs
  it (`/server cli <command>` in a one-off container): `job count`, `job
  get` (a row and a miss), `job list`, `job create` (and its usage error),
  `job cancel` read back;
- `tests/schedule/` runs `job count` as its schedule does and checks the
  run's record: one started and one finished line, one trace.

`livetest/run.sh` runs the suite (`w17ctl test --keep`) and then, on the same
stack, what no scenario can say: which services the surface lists over
reflection (and that CountJobs is on none), `ops-gateway-ctl` — built from its
own module, which no image carries — against the public surface, and both
binaries' `--version` and `--help`.

## Run it

```sh
w17ctl codegen
w17ctl test          # the generated suite: brings a stack up, runs it, tears it down
livetest/run.sh      # the suite, then the checks above on the same stack
```

Or bring the stack up and leave it running:

```sh
w17ctl stack up --build ops-postgres   # the database, and its schema
w17ctl stack up --build --no-sync      # the rest, after the seed
```
