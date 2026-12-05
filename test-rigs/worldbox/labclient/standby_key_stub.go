//go:build singbox && cgo && linux && !wb_standby_key

package main

// clientFeatures: built without the engine's standby-key call. run.sh
// adds the wb_standby_key tag when core/abi exports StandbyKey (it does
// since add-ons wave 2); a build without the tag lands here.
var clientFeatures = []string{}

func standbyKeyCmd(args []string) map[string]any {
	return map[string]any{"error": "not_built: wb-client was built without the wb_standby_key tag (run.sh sets it when core/abi exports StandbyKey)"}
}
