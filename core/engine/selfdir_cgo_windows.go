//go:build singbox && with_naive_outbound && with_purego && cgo && windows

package engine

// Windows twin of selfdir_cgo_linux.go. Not compiled on the build
// machine (no mingw there): kept correct by review until P2
// (specs/desktop-proxy-mode-v1.md §1.2).

/*
#include <windows.h>

// The path of the module this function was linked into
// (libdaalcore.dll), written into buf as UTF-16. Returns the length in
// UTF-16 units, 0 on failure. The handle is not reference-counted, so
// nothing needs freeing.
static DWORD daal_self_module_path(wchar_t *buf, DWORD n) {
	HMODULE h = NULL;
	if (!GetModuleHandleExW(GET_MODULE_HANDLE_EX_FLAG_FROM_ADDRESS | GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT,
			(LPCWSTR)(void *)&daal_self_module_path, &h)) {
		return 0;
	}
	return GetModuleFileNameW(h, buf, n);
}
*/
import "C"

import (
	"path/filepath"
	"sync"
	"unicode/utf16"
	"unsafe"
)

// engineSelfDir: see selfdir_cgo_linux.go.
var engineSelfDir = sync.OnceValue(func() string {
	buf := make([]uint16, 32768)
	n := int(C.daal_self_module_path((*C.wchar_t)(unsafe.Pointer(&buf[0])), C.DWORD(len(buf))))
	// GetModuleFileNameW returns the buffer size when it truncated.
	if n <= 0 || n >= len(buf) {
		return ""
	}
	return filepath.Dir(string(utf16.Decode(buf[:n])))
})
