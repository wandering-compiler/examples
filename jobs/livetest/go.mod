module github.com/wandering-compiler/examples/jobs/livetest

go 1.27.0

require (
	github.com/wandering-compiler/examples/jobs v0.0.0
	github.com/wandering-compiler/examples/jobs/w17/stubs v0.0.0
	github.com/wandering-compiler/sdk/go v0.3.15
	google.golang.org/genproto/googleapis/rpc v0.0.0-20260928230214-8a89bd6388cc
	google.golang.org/grpc v1.83.2
	google.golang.org/protobuf v1.36.12
)

require (
	github.com/go-jose/go-jose/v4 v4.1.9 // indirect
	golang.org/x/net v0.64.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

// The contract shared with the workers, and the generated pb stubs
// (`w17ctl codegen` writes them; they are not committed).
replace (
	github.com/wandering-compiler/examples/jobs => ../srcgo
	github.com/wandering-compiler/examples/jobs/w17/stubs => ../w17/stubs
)
