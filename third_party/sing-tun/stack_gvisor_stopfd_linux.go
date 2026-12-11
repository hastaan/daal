//go:build with_gvisor && linux

package tun

import (
	"os"
	"reflect"
	"strconv"
	"syscall"

	"github.com/sagernet/gvisor/pkg/tcpip/stack"
)

// DAAL PATCH (see ../DAAL-PATCH.md, change 2): close the stop eventfds of
// a gVisor fd endpoint once the stack that used it is closed.
//
// gVisor's fdbased.New gives every inbound dispatcher a stopfd.StopFD (an
// eventfd) that Attach(nil) writes to and nothing ever closes: the
// dispatchers' release() frees their buffers only, and endpoint.Close()
// is empty. So every sing-box instance with a TUN left one eventfd open
// for the life of the process (end-to-end rig finding SW-3). The
// dispatchers are private to fdbased, so the descriptors are read with
// reflect, and each one is closed only if it is still an eventfd. Called
// after Attach(nil), which stops the dispatchers and waits for their
// loops to end: nothing reads the eventfd any more.
func closeStopFDs(ep stack.LinkEndpoint) {
	if f, ok := ep.(*LinkEndpointFilter); ok {
		ep = f.LinkEndpoint
	}
	v := reflect.ValueOf(ep)
	if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() {
		return
	}
	e := v.Elem()
	if e.Kind() != reflect.Struct || e.Type().PkgPath() != "github.com/sagernet/gvisor/pkg/tcpip/link/fdbased" {
		return
	}
	ds := e.FieldByName("inboundDispatchers")
	if !ds.IsValid() || ds.Kind() != reflect.Slice {
		return
	}
	for i := 0; i < ds.Len(); i++ {
		d := ds.Index(i)
		if d.Kind() == reflect.Interface {
			d = d.Elem()
		}
		if d.Kind() == reflect.Pointer {
			if d.IsNil() {
				continue
			}
			d = d.Elem()
		}
		if d.Kind() != reflect.Struct {
			continue
		}
		sf := d.FieldByName("StopFD")
		if !sf.IsValid() || sf.Kind() != reflect.Struct {
			continue
		}
		efd := sf.FieldByName("EFD")
		if !efd.IsValid() || efd.Kind() != reflect.Int {
			continue
		}
		if fd := int(efd.Int()); fd >= 0 && isEventFD(fd) {
			_ = syscall.Close(fd)
		}
	}
}

// isEventFD: is descriptor fd of this process an eventfd? A descriptor
// number that was closed and handed out again for something else is left
// alone.
func isEventFD(fd int) bool {
	target, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd))
	return err == nil && target == "anon_inode:[eventfd]"
}
