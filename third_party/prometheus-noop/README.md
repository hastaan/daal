# third_party/prometheus-noop

A no-op stand-in for `github.com/prometheus/client_golang` (packages
`prometheus` and `prometheus/promhttp`), written for Daal. It is not a
copy of the real client: it has only the names hcloud-go v2 uses, and
every call does nothing.

Why. The publisher helper (`cmd/daal-deploy`, shipped in every APK as
`lib/<abi>/libdaal_deploy.so`) links hcloud-go for Hetzner. hcloud-go
imports the real client for one optional feature,
`hcloud.WithInstrumentation`, which Daal never calls
(`publisher/deploy/providers/hetzner` uses only `hcloud.WithToken`). The
real client brings protobuf, procfs and client_model with it: about
0.73 MB of the APK download and 2.5 MB on the phone, for metrics nobody
records.

Where it applies. Only `cmd/daal-deploy/go.mod` has

    replace github.com/prometheus/client_golang => ../../third_party/prometheus-noop

A `replace` applies only in the module being built, so `publisher`'s own
tests and every other module keep the real client.

Guards.
- `cmd/daal-deploy/noop_metrics_test.go` fails if anything under
  `publisher/` names `WithInstrumentation`.
- An hcloud-go update that uses more of the prometheus API fails the
  helper build with a missing name, never silently.

To drop it: delete the `replace` line, run `go mod tidy` in
`cmd/daal-deploy`, and delete this directory.
