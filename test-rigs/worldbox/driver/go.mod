module daal/test-rigs/worldbox/driver

go 1.25.0

require github.com/hetznercloud/hcloud-go/v2 v2.39.0

require (
	daal/bundle-go v0.0.0
	// The publisher side's fake GitHub API (fakegithub.go). Only that
	// package is imported; it uses the standard library alone.
	daal/publisher v0.0.0
)

require (
	filippo.io/age v1.1.1 // indirect
	golang.org/x/crypto v0.52.0 // indirect
	golang.org/x/sys v0.45.0 // indirect
)

replace daal/bundle-go => ../../../bundle/go

replace daal/publisher => ../../../publisher

replace daal/core => ../../../core
