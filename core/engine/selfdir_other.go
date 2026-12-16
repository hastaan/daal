//go:build singbox && with_naive_outbound && with_purego && !(cgo && ((linux && !android) || windows))

package engine

// engineSelfDir has no answer here: Android (which loads Cronet by
// soname, cronetLibraryArg), or a build without cgo. "" leaves Cronet to
// cronet-go's own search, as before selfdir_cgo_*.go existed.
func engineSelfDir() string { return "" }
