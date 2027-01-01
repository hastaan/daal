package sni

import "sort"

// SpareNames is how many spare names a pack lists for a relay. The engine
// shows at most three names per network and relay, ever (core/abi
// connect_ladder.go, ladderNamesPerRelay); a longer list would only tell
// whoever holds one pack more of them.
const SpareNames = 3

// Spare returns up to n hosts a relay's own-certificate families may
// present when their usual hello is stopped: audited hosts from the
// relay's own neighbourhood, so the name is one a server there could have,
// without the ones in exclude (the cover host the relay already shows on
// 443). Never widened past the neighbourhood: fewer names beat a far one.
//
// The same seed gives the same list, so signing a relay's pack again does
// not change it, and relays differ. The seed is spread apart from Pick's,
// so the first spare is not simply the cover host a re-provision of the
// same seed would choose.
func Spare(seed, region string, n int, exclude ...string) []Entry {
	skip := make(map[string]bool, len(exclude))
	for _, h := range exclude {
		skip[h] = true
	}
	c := append([]Entry(nil), filterOut(InZone(ZoneFor(region)), skip)...)
	seed += "\x00spare"
	sort.Slice(c, func(i, j int) bool {
		a, b := weight(seed, c[i].Host), weight(seed, c[j].Host)
		return a > b || (a == b && c[i].Host < c[j].Host)
	})
	if len(c) > n {
		c = c[:n]
	}
	return c
}
