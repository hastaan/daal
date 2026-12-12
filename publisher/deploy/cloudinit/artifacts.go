package cloudinit

import "strings"

// Pinned artefact manifests. The boot-time verifier shim
// (shim.sh.tmpl) downloads each artefact from the listed mirrors,
// verifies SHA-256 against `Sha256`, then verifies the Ed25519
// signature in `SigHex` against the embedded /etc/daal/release.pub.
//
// Updated by tools/release/pin-bump.py from the files
// tools/release/relay-release.sh stages, on each Daal relay release, as
// ONE commit with everything tools/release/README.md ("The pin bump")
// lists. The signing key for SigHex is the Daal release Ed25519
// key whose public half is embedded as DaalReleasePubKeyPEM.
//
// RELEASE COUPLING — read before changing cmd/daal-relay-mgmt.
//
// The publisher's own binary (daal-deploy) is rebuilt from source on
// every change; the BOX's binaries are pinned here by hash and only
// change when somebody rebuilds, re-signs and re-releases them. So any
// feature whose two halves live on opposite sides of that line is live
// on one side and absent on the other for as long as the pin is stale,
// and nothing in the build detects it. The couplings so far (none is
// outstanding since the 2026-12-12 pin, relay-v1.7.1):
//
//   - COVER SNI (Wave 2 Step 4). RESOLVED 2026-08-17: the pin below was
//     bumped to an artefact built from this tree, so a freshly provisioned
//     box echoes its own cover host on /users/provision. The record
//     fallback (`users-pack-sbp[x] --cover-sni`) remains as defence in
//     depth for boxes provisioned before this release — a raw CLI
//     invocation against such a box still needs the flag.
//
//   - IN-PLACE ROTATION (Wave 3 Step 7). RESOLVED 2026-08-18: the pin
//     below now carries the scoped `/rotate-credentials`, the key-free
//     `/rotate-tls`, the `/health` capability advertisement, the
//     rollback-on-failed-reload and the mutex serializing the mutating
//     routes. Relays provisioned before this pin still run the
//     pre-Step-7 handler and still fail CLOSED: the publisher probes
//     `/health` first (mgmt/capability.go) and refuses with
//     E_RELAY_TOO_OLD before sending a mutating byte, because the old
//     handler ignores `name`, rotates every recipient and re-keys the
//     box. Such a relay cannot be upgraded in place — provision a new
//     one.
//
//   - ADDRESS BINDING (Wave 3c). RESOLVED 2026-08-18, but with a
//     COUPLING THIS FILE ALONE CANNOT CARRY. `/bind-address` needs
//     CAP_NET_ADMIN, which is granted by `AmbientCapabilities` in
//     v2.yaml.tmpl — a unit file written once, at first boot. So this
//     feature is gated on the cloud-init template as well as on the
//     hash below, and a relay handed only the new binary correctly
//     reports `bind-address` unavailable (probeAddressBinding reads the
//     effective capability set from /proc/self/status rather than
//     assuming how it was started). L3 therefore requires a relay
//     provisioned FRESH from this tree; there is no upgrade path.
//
//   - MULTIPLEX (Wave 2 Step 5). Fails safe by construction: the
//     capability travels box→publisher (`mux_inbound`), so an
//     un-updated box reports nothing, the pack emits no mux block, and
//     the route works exactly as before — it just gets none of the
//     benefit until the artefact ships.
//
//   - OPT-IN FAMILIES (Wave 5: shadowsocks, anytls, tuic). RESOLVED
//     2026-11-19 (finding F-002): the pin below serves them. Unlike
//     multiplex this does NOT fail safe on its own: the operator-facing
//     half (the wizard's "More ways to connect", `provision --families`)
//     lives on the publisher's side and would offer them regardless of
//     the pin. It is gated by PinnedMgmtServesOptInFamilies, below the
//     manifests, which was false until this pin.
//
//   - MGMT TOKEN v2 (finding REL-1). RESOLVED 2026-11-19, AND IT DOES
//     NOT FAIL SAFE. The publisher in this tree signs the request into
//     every management token (mgmt.MintToken, format v2) and the daemon
//     built from this tree refuses anything else. The previous pin
//     (relay-v1.5.0) was a v1 daemon: a relay provisioned with it
//     booted, passed health, and answered 401 to the first
//     users-provision. There is deliberately no fallback to v1 in
//     either direction, so the pin and the publisher move together.
//
//   - AUTHENTICATED BOOTSTRAP (daal-relay-health; finding BOOT-1).
//     RESOLVED 2026-11-19, FAILS CLOSED. The publisher in this tree
//     pins a management-TLS fingerprint only when the health reply
//     authenticates it with the provisioning secret, and asks for it
//     under a path token derived from that secret
//     (publisher/deploy/health/bootstrap.go, spec
//     daal-relay-mgmt-v1.md §2.1). The daal-relay-health of
//     relay-v1.5.0 predates both: it answers the derived path with 404,
//     and Provision stops with health.ErrBootstrapRefused about ten
//     seconds after the box comes up. No fallback, for the reason MGMT
//     TOKEN v2 has none. So daal-relay-health is coupled to this tree
//     exactly as daal-relay-mgmt is: any change under
//     publisher/deploy/health or cmd/daal-relay-health means the
//     release script runs again.
//
//   - RELAY-V1.5.1. 2026-11-19: the pin below moved to relay-v1.5.1,
//     built from this tree. It carries token v2 (bound to method, path,
//     body digest and relay), the authenticated bootstrap (BOOT-1),
//     GET /identity, the opt-in families on the box (F-002), single-use
//     tokens, the naive ALPN key (INT-2), the single reload, and the
//     certificate re-issue on rotate-tls. A publisher from this tree
//     cannot manage a relay-v1.5.0 box, and that is deliberate: there
//     is no upgrade path and no downgrade — provision a new one.
//
//   - CDN DOOR (add-on 2, the way in through Cloudflare). RESOLVED
//     2026-11-21 by relay-v1.6.0, FAILS CLOSED. The publisher half
//     (mgmt.CDNDoorEnable, the add-ons screen) lives in this tree; the
//     box half is daal-relay-mgmt's POST /cdn, the ws-cdn-in inbound
//     kept in step with every provision and revoke, and the ufw rules
//     that open the door's port to Cloudflare's ranges only
//     (singbox_cdn.go, singbox_cdn_ufw.go). The daemon advertises it as
//     the `cdn` capability on /health; the publisher probes first and
//     refuses with ErrCDNDoorUnsupported before sending the origin key
//     to a box that lacks it — which every relay-v1.5.1 box does. Such
//     a relay cannot gain the door in place: provision a new one. The
//     cloud-init half (CDNUFWRules) is only the CLI opt-in that fetches
//     the ranges at provision time; without it /cdn writes the same
//     rules, so the binary alone is enough on a relay provisioned from
//     this tree.
//
//   - STANDBY ADDRESS BIND (add-on 1). RESOLVED 2026-11-21 by
//     relay-v1.6.0. A bound IPv4 address is added `scope link`
//     (address.go, addrAddArgv), so the box ANSWERS on a sealed standby
//     but never SOURCES traffic from it. A relay-v1.5.1 box binds it as
//     a global address: it still answers on it, so nothing fails, but
//     after a lost-and-regained DHCP lease its own outbound traffic
//     (recipients' sites included) can leave from the standby — the
//     sealed address shown to exactly the destinations a censor
//     watches. Does NOT fail safe and nothing detects it: put a standby
//     only on a relay provisioned from relay-v1.6.0. (The bind still
//     needs CAP_NET_ADMIN from the cloud-init unit — ADDRESS BINDING
//     above.)
//
//   - RELAYS STOP NAMING THE APP (review C1). Template AND binary, so
//     fresh relays only. cloud-init: `hostname: ubuntu`, the data-plane
//     certificate's subject is its own first name (the cover host, or
//     the address) instead of CN=daal-relay. daal-relay-mgmt: the mgmt
//     certificate is CN=localhost (was daal-relay-mgmt), a 401 names no
//     scheme, and rotate-tls re-issues a CN=daal-relay certificate with
//     a neutral subject (reported as `tls_certificate_subject`; naive
//     files handed out before it stop connecting). A relay-v1.5.1 box
//     keeps every one of the old names for its life.
//
//   - BOUND-ADDRESS KEEPER (F18) and RELAY-V1.7.1. RESOLVED 2026-12-12:
//     the pin below moved to relay-v1.7.1. On Ubuntu 24.04 a standby
//     address added with `ip addr add` is foreign to systemd-networkd,
//     which drops it whenever it restarts (unattended-upgrades did, on
//     day one, on both walk relays of 2026-12-11). This daal-relay-mgmt
//     writes a KeepConfiguration=static drop-in for the interface, puts a
//     recorded address back within 30 s if it goes anyway, and reports
//     `bound_addresses` on /identity (proven on a KVM VM of the noble
//     image by test-rigs/networkd-keep-vm, 2026-12-11, step E included).
//     The template half (mgmt waits up to 90 s for time sync) ships with
//     this tree. A relay-v1.7.0 box loses its standby on the next
//     networkd restart and does not get it back: provision a new one
//     before turning a standby on. Not a protocol break: a publisher
//     from this tree still manages a relay-v1.7.0 box; bound_addresses
//     is optional and absent there.
//
//   - RELAY-V1.7.0 (finishing plan, wave 3). RESOLVED 2026-12-10: the
//     pin below moved to relay-v1.7.0 (specs/relay-v1.7.0.md). Its
//     daal-relay-mgmt renews the data-plane certificate by itself,
//     keeps address-verb nonces across a restart, changes the anytls
//     padding on /rotate-tls, logs at fatal and states relay_release on
//     /identity; the template half (site name, journald caps, the pinned
//     SSH host key, Hysteria 2 off) ships with this tree. A relay-v1.6.0
//     box keeps its 90-day certificate, its in-memory nonces and the
//     cover name on its pinned-certificate ports, and the helper calls it
//     older (`relay.older`). sing-box is the same bytes as relay-v1.6.0.
//
//   - RELAY-V1.6.0. 2026-11-21: the pin below moved to relay-v1.6.0,
//     built from this tree (go1.26.8, as relay-v1.5.1). sing-box is the
//     same bytes as relay-v1.5.1; daal-relay-mgmt carries the three
//     entries above; daal-relay-health is rebuilt because it links
//     publisher/deploy/health, which gained ways.go (the publisher's
//     relay health check) — no change to the bootstrap it answers.
//     Unlike relay-v1.5.1 this is NOT a protocol break: token v2 and
//     the authenticated bootstrap are unchanged, so a publisher from
//     this tree still manages a relay-v1.5.1 box; what that box lacks
//     is refused (CDN) or silently weaker (standby), as said above.
//
// When re-releasing, bump BOTH Sha256 and SigHex for daal-relay-mgmt-*
// AND daal-relay-health-* (the snippet does), keep
// PinnedMgmtServesOptInFamilies (and its TS mirror) true — it has been
// since relay-v1.5.1 — and re-run the provisioner-vs-client cross-check
// (publisher/deploy/providers/hetzner/cover_sni_singbox_test.go).

// WHERE THE PROGRAMS ARE DOWNLOADED FROM (specs/relay-v1.7.0.md §11).
//
// Every download address of every pinned artefact is built by
// mirrorsFor from the three settings below, so moving the repository or
// adding a host is a change of one constant, not of ten addresses. The
// box checks each file's SHA-256 and its Ed25519 signature against
// release.pub whatever host served it (shim.sh.tmpl), so a host is
// trusted for availability only and a hostile one can only fail.
//
// tools/release/pin-bump.py rewrites these constants (--tag, --repo,
// --second-host) together with the hashes and signatures below.

// ReleaseRepo is the one place the repository holding the relay
// releases is named ("owner/name" on github.com).
const ReleaseRepo = "hastaan/daal"

// SecondHost is the third download address of every artefact, a
// pattern with {tag} and {file} in it (backlog REL-MIRROR). It is meant
// to be on a host that is NOT GitHub, for example
// "https://dl.example.org/{tag}/{file}". Since 2026-12-10 it is, as a
// stopgap, the releases of a second GitHub repository, hastaan/assets,
// which holds the same files (SecondHostIsGitHub below; backlog
// SECOND-HOST-GITHUB). Empty, every artefact has exactly the two GitHub
// addresses it had before wave 3, byte for byte.
const SecondHost = "https://github.com/hastaan/assets/releases/download/{tag}/{file}"

// SecondHostIsGitHub is true while SecondHost is, as a stopgap, a release
// address in a second GitHub repository (owner, 2026-12-10, until a host
// that is not GitHub is chosen; backlog SECOND-HOST-GITHUB). It is then a
// different repository from ReleaseRepo, so a deleted or renamed
// repository still leaves one address, but a closed account or GitHub
// blocked at the hosting company leaves none. pin-bump.py sets both
// together and only with --github-for-now; the test reads them together.
const SecondHostIsGitHub = true

// PinnedRelayRelease is the release tag the hashes below were built
// for. The helper compares a relay's stated release with it (the
// health report's `relay.older`).
const PinnedRelayRelease = "relay-v1.7.1"

// mirrorsFor lists the download addresses of one release file, in the
// order the box tries them: the GitHub release tag, the GitHub mirror
// tag, then SecondHost when it is set.
func mirrorsFor(tag, file string) []string {
	return mirrorsWith(ReleaseRepo, SecondHost, tag, file)
}

func mirrorsWith(repo, second, tag, file string) []string {
	base := "https://github.com/" + repo + "/releases/download/"
	out := []string{
		base + tag + "/" + file,
		base + tag + "-mirror/" + file,
	}
	if second != "" {
		out = append(out, strings.NewReplacer("{tag}", tag, "{file}", file).Replace(second))
	}
	return out
}

// Artifact is one pinned binary the box fetches and installs.
type Artifact struct {
	Name      string   `json:"name"`       // versioned release name (e.g. "sing-box-1.10.0-linux-amd64")
	InstallAs string   `json:"install_as"` // final basename in /usr/local/bin/ (e.g. "sing-box")
	Sha256    string   `json:"sha256"`     // hex; lowercase
	SigHex    string   `json:"sig_hex"`    // Ed25519 signature over the binary, hex
	Mirrors   []string `json:"mirrors"`    // tried in order; first verified wins
}

// ArtifactManifest is the JSON shape written to /etc/daal/artifacts.json.
type ArtifactManifest struct {
	Version   string     `json:"version"`
	Artefacts []Artifact `json:"artefacts"`
}

var V15Artifacts = ArtifactManifest{
	Version: "v1.5.0",
	Artefacts: []Artifact{
		{
			Name:      "sing-box-1.13.12-linux-amd64",
			InstallAs: "sing-box",
			Sha256:    "989e848637725005fdac7f1d3fa3d6eeb16992c5e0a68789da96b6b3fde06ea2",
			SigHex:    "ff5ba04d6dddee1bd3350cccb828f366efc6f95d5b73ea98f49679001a45be543810fbfeb3c9d0737b12e0dd3fb050c48b7d629278d74bd0f9e4a4a1630eb10a",
			Mirrors:   mirrorsFor(PinnedRelayRelease, "sing-box-1.13.12-linux-amd64"),
		},
		{
			Name:      "daal-relay-health-0.1.0-linux-amd64",
			InstallAs: "daal-relay-health",
			Sha256:    "832cc1be94094dba4673781e4ad53207934a405f465d03b2cbb84f77160e1e53",
			SigHex:    "7ca0a7c7f57a0e0b289f5df7d5cdacff620932745a7bdc220060bddb1f86fc4a704bd69e2feae96176d6f33383f59b36bdb1ce349dbf1dff7d038f98c7aa9d08",
			Mirrors:   mirrorsFor(PinnedRelayRelease, "daal-relay-health-0.1.0-linux-amd64"),
		},
	},
}

var V2Artifacts = ArtifactManifest{
	Version: "v2.0.0",
	Artefacts: []Artifact{
		{
			Name:      "sing-box-1.13.12-linux-amd64",
			InstallAs: "sing-box",
			Sha256:    "989e848637725005fdac7f1d3fa3d6eeb16992c5e0a68789da96b6b3fde06ea2",
			SigHex:    "ff5ba04d6dddee1bd3350cccb828f366efc6f95d5b73ea98f49679001a45be543810fbfeb3c9d0737b12e0dd3fb050c48b7d629278d74bd0f9e4a4a1630eb10a",
			Mirrors:   mirrorsFor(PinnedRelayRelease, "sing-box-1.13.12-linux-amd64"),
		},
		{
			Name:      "daal-relay-health-0.1.0-linux-amd64",
			InstallAs: "daal-relay-health",
			Sha256:    "832cc1be94094dba4673781e4ad53207934a405f465d03b2cbb84f77160e1e53",
			SigHex:    "7ca0a7c7f57a0e0b289f5df7d5cdacff620932745a7bdc220060bddb1f86fc4a704bd69e2feae96176d6f33383f59b36bdb1ce349dbf1dff7d038f98c7aa9d08",
			Mirrors:   mirrorsFor(PinnedRelayRelease, "daal-relay-health-0.1.0-linux-amd64"),
		},
		{
			Name:      "daal-relay-mgmt-0.1.0-linux-amd64",
			InstallAs: "daal-relay-mgmt",
			Sha256:    "4ae33de8344052afb6049d2e899c8b45b6922a08a94624805780b2c76b56a132",
			SigHex:    "14b0c5dbdfcf139df8cc72c5b58cb10d10a6db24337bbc579a1c1722607654f6a83fca86873d7e6da9e277592fc1809b84297ee9c2ee7b69c7ae6f0a4f249e0f",
			Mirrors:   mirrorsFor(PinnedRelayRelease, "daal-relay-mgmt-0.1.0-linux-amd64"),
		},
	},
}

// PinnedMgmtServesOptInFamilies says whether the daal-relay-mgmt pinned
// in V2Artifacts above — the ONLY mgmt daemon an app- or CLI-provisioned
// relay ever downloads — serves the opt-in families in
// OptInFamiliesOfMgmt (finding F-002).
//
// It is true since relay-v1.5.1 (2026-11-19). It was false while the
// pinned 0.1.0 artefact was Sha256 e8cb16e8…, which was
// built before those families landed in cmd/daal-relay-mgmt: it creates
// no `ss-in` / `anytls-in`, returns no `ss_password` / `anytls_password`
// / `tuic_uuid`, and so a relay asked for one of them gets no such
// route in any connection file — while a signed manifest that names
// anytls still stamps the file spec_version 5, which older apps refuse
// whole. All of the cost, none of the benefit.
//
// Everything that OFFERS these families to an operator reads this one
// constant instead of promising them:
//
//   - the build wizard's "More ways to connect" switches are shown but
//     cannot be ticked, with the reason (client-ui/src/publisher
//     /extraFamilies.ts mirrors this value; tools/check-toolbox-profiles
//     .mjs and extraFamilies.test.tsx fail when the two disagree);
//   - `daal-deploy provision --families …` says "will be ASKED to
//     serve" and names what the release cannot serve yet
//     (publisher/deploy/cli/cli_families.go).
//
// FLIP IT TO true IN THE SAME COMMIT THAT BUMPS Sha256/SigHex of
// daal-relay-mgmt-* to an artefact built from a tree that has
// cmd/daal-relay-mgmt/families.go, and set the TS mirror with it.
// TestPinnedMgmtOptInGateMatchesThePin fails on a bump that forgets to,
// and on a flip without a bump. The acceptance test for the flip is the
// rig world `release.all-families` (`./run.sh clean`, pinned) going
// green.
const PinnedMgmtServesOptInFamilies = true

// mgmtPinBeforeOptInFamilies is the SHA-256 of the last released
// daal-relay-mgmt that predates the opt-in families. While the pin
// equals it, PinnedMgmtServesOptInFamilies must be false.
const mgmtPinBeforeOptInFamilies = "e8cb16e8ef021dd60d5d7aee60bd4b93e495e571d3d514a0b75c0695765df66b"

// OptInFamiliesOfMgmt are the families whose relay half lives in
// daal-relay-mgmt and landed after the artefact named by
// mgmtPinBeforeOptInFamilies. In serving order of iran-default.
var OptInFamiliesOfMgmt = []string{"shadowsocks", "anytls", "tuic"}

// NotServedByPinnedMgmt returns, in the order given, the families of
// the list that a relay provisioned from this build would be asked to
// serve but whose pinned mgmt daemon cannot. Nil when the pin serves
// everything asked.
func NotServedByPinnedMgmt(families []string) []string {
	return notServedBy(PinnedMgmtServesOptInFamilies, families)
}

func notServedBy(servesOptIn bool, families []string) []string {
	if servesOptIn {
		return nil
	}
	var out []string
	for _, f := range families {
		for _, o := range OptInFamiliesOfMgmt {
			if f == o {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

// DaalReleasePubKeyPEM is the Ed25519 public key the verifier shim
// uses to validate artefact signatures.
const DaalReleasePubKeyPEM = `-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEATGVDyH8Gzd+qu2HYpmw/nfwgKNxXm27DEpaQZDAz2W8=
-----END PUBLIC KEY-----`
