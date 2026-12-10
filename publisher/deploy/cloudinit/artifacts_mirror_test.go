package cloudinit

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
)

// With an empty SecondHost the addresses are exactly the two GitHub
// ones every relay was built from before wave 3 (relay-v1.6.0 and
// older): the change to mirrorsFor moved no byte of that user data.
func TestMirrorsWith_EmptySecondHostIsTheTwoGitHubAddresses(t *testing.T) {
	got := mirrorsWith("hastaan/daal", "", "relay-v1.6.0", "sing-box-1.13.12-linux-amd64")
	want := []string{
		"https://github.com/hastaan/daal/releases/download/relay-v1.6.0/sing-box-1.13.12-linux-amd64",
		"https://github.com/hastaan/daal/releases/download/relay-v1.6.0-mirror/sing-box-1.13.12-linux-amd64",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

// The pinned addresses since 2026-12-10 (relay-v1.7.0): the two tags in
// hastaan/daal, then the stopgap second host hastaan/assets (backlog
// SECOND-HOST-GITHUB), in that order and nothing else. The tag is the
// pinned one, so a pin bump leaves this test as it is; a move of the
// repository or of the second host must change it.
func TestMirrorsFor_PinnedIsTheThreeAddresses(t *testing.T) {
	const file = "daal-relay-mgmt-0.1.0-linux-amd64"
	got := mirrorsFor(PinnedRelayRelease, file)
	tag := PinnedRelayRelease
	want := []string{
		"https://github.com/hastaan/daal/releases/download/" + tag + "/" + file,
		"https://github.com/hastaan/daal/releases/download/" + tag + "-mirror/" + file,
		"https://github.com/hastaan/assets/releases/download/" + tag + "/" + file,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	for _, m := range []ArtifactManifest{V15Artifacts, V2Artifacts} {
		for _, a := range m.Artefacts {
			if a.Name == file && !reflect.DeepEqual(a.Mirrors, want) {
				t.Errorf("%s: pinned mirrors %v\nwant %v", a.Name, a.Mirrors, want)
			}
		}
	}
}

// Every pinned address is https, names the pinned tag and the file,
// and the artefacts all come from the one repository setting.
func TestPinnedMirrors_HTTPSTagAndFile(t *testing.T) {
	for _, m := range []ArtifactManifest{V15Artifacts, V2Artifacts} {
		for _, a := range m.Artefacts {
			if len(a.Mirrors) < 2 {
				t.Errorf("%s: %d mirrors, want at least 2", a.Name, len(a.Mirrors))
			}
			for _, raw := range a.Mirrors {
				u, err := url.Parse(raw)
				if err != nil || u.Scheme != "https" || u.Host == "" {
					t.Errorf("%s: mirror %q is not an https address", a.Name, raw)
					continue
				}
				if !strings.Contains(raw, PinnedRelayRelease) {
					t.Errorf("%s: mirror %q does not name the pinned tag %s", a.Name, raw, PinnedRelayRelease)
				}
				if !strings.HasSuffix(raw, "/"+a.Name) {
					t.Errorf("%s: mirror %q does not end in the file name", a.Name, raw)
				}
			}
			if !strings.Contains(a.Mirrors[0], "/"+ReleaseRepo+"/") {
				t.Errorf("%s: first mirror %q is not in %s", a.Name, a.Mirrors[0], ReleaseRepo)
			}
		}
	}
}

// A second host fills the third place, on a host that is not GitHub.
func TestMirrorsWith_SecondHostIsThirdAndNotGitHub(t *testing.T) {
	got := mirrorsWith("someone/else", "https://dl.example.org/r/{tag}/{file}", "relay-v1.7.0", "daal-relay-mgmt-0.1.0-linux-amd64")
	if len(got) != 3 {
		t.Fatalf("got %d mirrors, want 3: %v", len(got), got)
	}
	if got[2] != "https://dl.example.org/r/relay-v1.7.0/daal-relay-mgmt-0.1.0-linux-amd64" {
		t.Errorf("third mirror = %q", got[2])
	}
	if !strings.HasPrefix(got[0], "https://github.com/someone/else/releases/download/relay-v1.7.0/") {
		t.Errorf("first mirror = %q, want the repository setting", got[0])
	}
	u, _ := url.Parse(got[2])
	if h := strings.ToLower(u.Hostname()); h == "github.com" || strings.HasSuffix(h, ".github.com") {
		t.Errorf("third mirror is on GitHub: %q", got[2])
	}
}

// The constants themselves: a second host, once set, must be https,
// name both {tag} and {file}, and not be GitHub unless SecondHostIsGitHub
// says so and it is another repository (pin-bump.py refuses the same;
// this catches a hand edit).
func TestReleaseSettings_AreWellFormed(t *testing.T) {
	if parts := strings.Split(ReleaseRepo, "/"); len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		t.Errorf("ReleaseRepo %q is not owner/name", ReleaseRepo)
	}
	if !strings.HasPrefix(PinnedRelayRelease, "relay-v") {
		t.Errorf("PinnedRelayRelease %q is not a relay-vX.Y.Z tag", PinnedRelayRelease)
	}
	if SecondHost == "" {
		return
	}
	u, err := url.Parse(strings.NewReplacer("{tag}", "t", "{file}", "f").Replace(SecondHost))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		t.Errorf("SecondHost %q is not an https pattern", SecondHost)
	}
	if !strings.Contains(SecondHost, "{tag}") || !strings.Contains(SecondHost, "{file}") {
		t.Errorf("SecondHost %q must contain {tag} and {file}", SecondHost)
	}
	h := strings.ToLower(u.Hostname())
	onGitHub := h == "github.com" || strings.HasSuffix(h, ".github.com") || strings.HasSuffix(h, "githubusercontent.com")
	if onGitHub != SecondHostIsGitHub {
		t.Errorf("SecondHost %q on GitHub = %v, but SecondHostIsGitHub = %v; set both with pin-bump.py", SecondHost, onGitHub, SecondHostIsGitHub)
	}
	if onGitHub {
		// The stopgap (owner, 2026-12-10): only another repository's
		// release address, never ReleaseRepo's own.
		prefix := "https://github.com/"
		suffix := "/releases/download/{tag}/{file}"
		repo := strings.TrimSuffix(strings.TrimPrefix(SecondHost, prefix), suffix)
		if !strings.HasPrefix(SecondHost, prefix) || !strings.HasSuffix(SecondHost, suffix) || strings.Count(repo, "/") != 1 {
			t.Errorf("SecondHost %q on GitHub must be https://github.com/OWNER/NAME%s", SecondHost, suffix)
		}
		if strings.EqualFold(repo, ReleaseRepo) {
			t.Errorf("SecondHost %q is ReleaseRepo's own address; it adds nothing", SecondHost)
		}
	}
}
