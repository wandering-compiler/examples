module github.com/wandering-compiler/examples/jobs/worker

go 1.27.0

require (
	github.com/wandering-compiler/examples/jobs v0.0.0
	github.com/wandering-compiler/plugins/cluster v0.0.0
	google.golang.org/grpc v1.83.2
	google.golang.org/protobuf v1.36.12
)

require (
	github.com/wandering-compiler/sdk/go v0.3.15 // indirect
	golang.org/x/net v0.64.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20260928230214-8a89bd6388cc // indirect
)

// The contract shared with the Jobs service, and the cluster plugin's worker
// library from the plugin tree vendored into this project.
replace (
	github.com/wandering-compiler/examples/jobs => ../srcgo
	github.com/wandering-compiler/plugins/cluster => ../proto/plugins/cluster/src
)
