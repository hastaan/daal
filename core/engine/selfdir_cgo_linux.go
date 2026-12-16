//go:build singbox && with_naive_outbound && with_purego && cgo && linux && !android

package engine

/*
#cgo LDFLAGS: -ldl
#define _GNU_SOURCE
#include <dlfcn.h>
#include <stddef.h>

// The path of the module (shared library or executable) this function
// was linked into: libdaalcore.so on the desktop, the executable when
// the engine is linked into one. NULL when the loader cannot say.
static const char *daal_self_module_path(void) {
	Dl_info info;
	if (dladdr((void *)&daal_self_module_path, &info) == 0 || info.dli_fname == NULL) {
		return NULL;
	}
	return info.dli_fname;
}
*/
import "C"

import (
	"os"
	"path/filepath"
	"sync"
)

// engineSelfDir is the directory of the module that holds the engine
// code, where a desktop build ships libcronet.so (cronetLibraryArg).
// "" when it cannot be found, which leaves Cronet to cronet-go's own
// search.
var engineSelfDir = sync.OnceValue(func() string {
	if p := C.daal_self_module_path(); p != nil {
		s := C.GoString(p)
		// For the main executable glibc reports argv[0], which can be
		// relative; os.Executable is the reliable answer for that case.
		if filepath.IsAbs(s) {
			return filepath.Dir(s)
		}
	}
	if exe, err := os.Executable(); err == nil {
		return filepath.Dir(exe)
	}
	return ""
})
