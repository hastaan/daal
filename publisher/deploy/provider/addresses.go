package provider

import (
	"context"
	"net"
)

// AddressLister is the optional, read-only half of an adapter that can
// say which addresses the hosting company routes to a relay's server
// (F19): the server's own IPv4 plus every floating IP attached to it.
// The management client asks only when none of the record's own
// addresses answered.
type AddressLister interface {
	RelayAddresses(ctx context.Context, rec *OperatorRecord) ([]net.IP, error)
}
