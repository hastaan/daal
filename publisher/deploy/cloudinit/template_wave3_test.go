package cloudinit

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v3"

	"daal/publisher/deploy/relayconf"
	"daal/publisher/deploy/relayports"
)

// Wave 3 (relay-v1.7.0 template, specs/relay-v1.7.0.md): the site name
// certificate, the relay logs, the provisioning host key.

const wave3Cover = "mirror.xtom.de"

// throwawayHostKey makes an SSH host key for one test. Never a real key.
func throwawayHostKey(t *testing.T) (privPEM, pub string) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	sp, err := ssh.NewPublicKey(priv.Public())
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(block)), strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sp)))
}

func wave3Input(t *testing.T, site string, withHostKey bool) RenderInputV2 {
	t.Helper()
	in := fixedInputV2()
	in.SingBoxConfigJSON = relayconf.SingBoxConfigForFamilies(wave3Cover, []string{"vless-reality", "websocket-tls", "naive"})
	in.CoverSNI = wave3Cover
	in.Families = []string{"vless-reality", "websocket-tls", "naive"}
	in.DataPlanePorts = relayports.FirewallPortsFor(in.Families)
	in.SiteName = site
	if withHostKey {
		in.SSHHostKeyPrivatePEM, in.SSHHostKeyPublic = throwawayHostKey(t)
	}
	return in
}

// certLines are the lines of the first-boot certificate recipe that
// decide what the certificate names: the SAN and CN assignments and the
// openssl call.
func certLines(body []byte) []string {
	var out []string
	for _, l := range strings.Split(string(body), "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "#") {
			continue
		}
		if strings.Contains(t, "DAAL_SAN") || strings.Contains(t, "DAAL_CN") ||
			strings.HasPrefix(t, "run openssl req") || strings.HasPrefix(t, "-keyout") ||
			strings.HasPrefix(t, "-days") || strings.HasPrefix(t, "-addext") {
			out = append(out, t)
		}
	}
	return out
}

func TestRenderV2_SiteNameCertificate(t *testing.T) {
	body, err := RenderV2(wave3Input(t, "www.bluefield.com", false))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(body, []byte("  - path: /etc/daal/site-name\n    permissions: '0644'\n    owner: root:root\n    content: |\n      www.bluefield.com\n")) {
		t.Errorf("no /etc/daal/site-name file with the name")
	}
	lines := certLines(body)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, `DAAL_SAN="DNS:www.bluefield.com"`) || !strings.Contains(joined, `DAAL_CN="www.bluefield.com"`) {
		t.Errorf("certificate is not named after the site:\n%s", joined)
	}
	if strings.Contains(joined, "IP:") {
		t.Errorf("site-name certificate has an IP SAN:\n%s", joined)
	}
	if strings.Contains(joined, wave3Cover) {
		t.Errorf("site-name certificate names the cover host:\n%s", joined)
	}
	// The cover host is still REALITY's, on 443.
	if !bytes.Contains(body, []byte("  - path: /etc/daal/cover-sni")) {
		t.Errorf("cover-sni file missing")
	}
}

// Without a site name the certificate is the one every relay had before
// wave 3, line for line (what bec1054 rendered).
func TestRenderV2_NoSiteNameCertificateUnchanged(t *testing.T) {
	body, err := RenderV2(wave3Input(t, "", false))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`DAAL_SAN="IP:${DAAL_IP4}"`,
		`[ -n "$DAAL_IP6" ] && DAAL_SAN="${DAAL_SAN},IP:${DAAL_IP6}"`,
		`DAAL_CN="${DAAL_IP4}"`,
		`DAAL_SAN="${DAAL_SAN},DNS:` + wave3Cover + `"`,
		`DAAL_CN="` + wave3Cover + `"`,
		`if [ "${#DAAL_CN}" -gt 64 ]; then DAAL_CN="${DAAL_IP4}"; fi`,
		`if [ -z "$DAAL_CN" ]; then DAAL_CN="${DAAL_IP6:-localhost}"; fi`,
		`run openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \`,
		`-keyout /etc/daal/tls-key.pem -out /etc/daal/tls-cert.pem \`,
		`-days 90 -nodes -subj "/CN=${DAAL_CN}" \`,
		`-addext "subjectAltName=${DAAL_SAN}"`,
	}
	got := certLines(body)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("certificate lines changed without a site name:\ngot:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if bytes.Contains(body, []byte("/etc/daal/site-name")) {
		t.Errorf("site-name file written without a site name")
	}
}

func TestRenderV2_RefusesABadSiteName(t *testing.T) {
	for _, bad := range []string{"1.2.3.4", "nodot", "Upper.com", "a b.com", "x.y\nruncmd: [evil]", "mydaal.com",
		strings.Repeat("a", 37) + ".com"} {
		if _, err := RenderV2(wave3Input(t, bad, false)); err == nil {
			t.Errorf("site name %q accepted", bad)
		}
	}
}

func TestRenderV2_RelayLogs(t *testing.T) {
	body, err := RenderV2(wave3Input(t, "bluefield.com", false))
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	for _, want := range []string{
		"  - path: /etc/systemd/journald.conf.d/50-daal.conf\n    permissions: '0644'\n    content: |\n      [Journal]\n      Storage=volatile\n      RuntimeMaxUse=16M\n      MaxRetentionSec=2day\n      MaxFileSec=1day\n      ForwardToSyslog=no\n",
		"    run ufw --force enable\n    # RELAY-LOGS: no firewall log, the journal settings above, no syslog.\n    ufw logging off || true\n    systemctl restart systemd-journald || true\n    systemctl disable --now rsyslog 2>/dev/null || true\n",
		`"log": {"level": "fatal", "timestamp": false}`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("rendered user data lacks:\n%s", want)
		}
	}
	// The clearing runs after the window: after `sleep 300`, before the
	// script ends, and every log it names is emptied.
	sleep := strings.Index(s, "    sleep 300\n")
	clear := strings.Index(s, "/var/log/auth.log")
	end := strings.LastIndex(s, "    DAAL_PROVISION\n")
	if sleep < 0 || clear < sleep || end < clear {
		t.Fatalf("log clearing not between the window and the end (sleep %d, clear %d, end %d)", sleep, clear, end)
	}
	tail := s[clear:end]
	for _, want := range []string{"/var/log/syslog", "/var/log/kern.log", "/var/log/ufw.log", "/var/log/wtmp",
		"/var/log/btmp", "/var/log/lastlog", `: > "$f"`, "rm -rf /var/log/journal/*", "journalctl --vacuum-time=1s"} {
		if !strings.Contains(tail, want) {
			t.Errorf("log clearing lacks %q", want)
		}
	}
	// Every new line tolerates the rig, where these tools are stubs.
	for _, l := range []string{"ufw logging off", "systemctl restart systemd-journald", "systemctl disable --now rsyslog",
		"rm -rf /var/log/journal/*", "journalctl --rotate", "journalctl --vacuum-time=1s"} {
		i := strings.Index(s, l)
		line := s[i : i+strings.Index(s[i:], "\n")]
		if !strings.Contains(line, "|| true") {
			t.Errorf("%q can fail the provisioning script: %q", l, line)
		}
	}
}

func TestRenderV2_SSHHostKey(t *testing.T) {
	in := wave3Input(t, "bluefield.com", true)
	body, err := RenderV2(in)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(body[bytes.IndexByte(body, '\n')+1:], &doc); err != nil {
		t.Fatalf("rendered YAML does not parse: %v", err)
	}
	if doc["ssh_deletekeys"] != true {
		t.Errorf("ssh_deletekeys = %v, want true", doc["ssh_deletekeys"])
	}
	if g, ok := doc["ssh_genkeytypes"].([]any); !ok || len(g) != 0 {
		t.Errorf("ssh_genkeytypes = %v, want []", doc["ssh_genkeytypes"])
	}
	keys, _ := doc["ssh_keys"].(map[string]any)
	if keys == nil {
		t.Fatal("no ssh_keys")
	}
	if keys["ed25519_public"] != in.SSHHostKeyPublic {
		t.Errorf("ed25519_public = %v", keys["ed25519_public"])
	}
	priv, _ := keys["ed25519_private"].(string)
	if priv != strings.TrimSpace(in.SSHHostKeyPrivatePEM)+"\n" {
		t.Errorf("ed25519_private did not survive YAML")
	}
	if _, err := ssh.ParsePrivateKey([]byte(priv)); err != nil {
		t.Errorf("ed25519_private does not parse: %v", err)
	}
	// The rest of the document is intact.
	for _, k := range []string{"ssh_authorized_keys", "write_files", "runcmd", "bootcmd"} {
		if _, ok := doc[k]; !ok {
			t.Errorf("top-level %q lost", k)
		}
	}
	// Without a host key nothing of it is rendered.
	plain, err := RenderV2(wave3Input(t, "bluefield.com", false))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(plain, []byte("ssh_keys")) || bytes.Contains(plain, []byte("ssh_deletekeys")) {
		t.Errorf("host key block rendered without a host key")
	}
}

func TestRenderV2_HostKeyBothOrNeither(t *testing.T) {
	priv, pub := throwawayHostKey(t)
	for _, c := range []struct{ priv, pub string }{{priv, ""}, {"", pub}, {"not a key", pub}, {priv, "ssh-rsa AAAA"},
		{priv, "ssh-ed25519 not*base64"}, {priv + "\nruncmd: [x]", pub}} {
		in := wave3Input(t, "", false)
		in.SSHHostKeyPrivatePEM, in.SSHHostKeyPublic = c.priv, c.pub
		_, err := RenderV2(in)
		if err == nil {
			t.Errorf("accepted host key pair %q / %q", c.priv[:min(len(c.priv), 20)], c.pub)
			continue
		}
		if strings.Contains(err.Error(), "PRIVATE KEY-----\n") || (len(priv) > 60 && strings.Contains(err.Error(), priv[40:60])) {
			t.Errorf("error carries the key: %v", err)
		}
	}
}

// Hetzner refuses user data over 32 KiB. The fullest render this
// release can make (every family, a site name, a host key, three
// download addresses per file) must fit with room to spare.
func TestRenderV2_FullestRenderFitsHetzner(t *testing.T) {
	saved := V2Artifacts
	t.Cleanup(func() { V2Artifacts = saved })
	cp := V2Artifacts
	cp.Artefacts = append([]Artifact(nil), saved.Artefacts...)
	for i := range cp.Artefacts {
		cp.Artefacts[i].Mirrors = mirrorsWith(ReleaseRepo, "https://downloads.example-second-host.org/daal/{tag}/{file}",
			"relay-v1.7.0", cp.Artefacts[i].Name)
	}
	V2Artifacts = cp
	all := []string{"vless-reality", "websocket-tls", "naive", "hysteria2", "shadowsocks", "anytls", "tuic"}
	in := wave3Input(t, "static.bluefieldworkshop.online", true)
	in.SingBoxConfigJSON = relayconf.SingBoxConfigForFamilies(wave3Cover, all)
	in.Families = all
	in.DataPlanePorts = relayports.FirewallPortsFor(all)
	body, err := RenderV2(in)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(body, []byte("downloads.example-second-host.org/daal/relay-v1.7.0/daal-relay-mgmt-0.1.0-linux-amd64")) {
		t.Fatal("third mirror not rendered")
	}
	const hetznerLimit = 32 * 1024
	if len(body) >= hetznerLimit-4096 {
		t.Fatalf("user data is %d bytes; Hetzner's limit is %d and less than 4 KiB is left", len(body), hetznerLimit)
	}
	t.Logf("fullest user data: %d bytes", len(body))
}

// RELAY-TIME-SYNC (review R3A-4): the management service waits for an
// NTP-set clock before its certificate renewal check at start. After=
// time-sync.target alone did nothing: on Ubuntu only
// systemd-time-wait-sync reaches that target and it is disabled. So the
// unit pulls the wait service in (Wants=, never the target itself,
// systemd.special(7)) and a drop-in bounds the wait, which upstream
// leaves infinite.
func TestRenderV2_MgmtOrderedAfterTimeSync(t *testing.T) {
	out, err := RenderV2(fixedInputV2())
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	i := strings.Index(s, "path: /etc/systemd/system/daal-relay-mgmt.service")
	if i < 0 {
		t.Fatal("no daal-relay-mgmt.service in the render")
	}
	unit := s[i:]
	if j := strings.Index(unit, "[Service]"); j > 0 {
		unit = unit[:j]
	}
	var after, wants string
	for _, l := range strings.Split(unit, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "After=") {
			after = l
		}
		if strings.HasPrefix(l, "Wants=") {
			wants = l
		}
	}
	if !strings.Contains(" "+strings.TrimPrefix(after, "After=")+" ", " time-sync.target ") {
		t.Errorf("daal-relay-mgmt.service is not ordered after time-sync.target: %q", after)
	}
	if !strings.Contains(after, "network-online.target") || !strings.Contains(after, "sing-box.service") {
		t.Errorf("the existing ordering was lost: %q", after)
	}
	if strings.Contains(" "+strings.TrimPrefix(wants, "Wants=")+" ", " time-sync.target ") {
		t.Errorf("time-sync.target is pulled in (%q); order after it only", wants)
	}
	// Something has to start the wait, or the ordering is against a
	// target nothing reaches.
	const wait = "systemd-time-wait-sync.service"
	if !strings.Contains(wants, wait) || !strings.Contains(after, wait) {
		t.Errorf("daal-relay-mgmt.service does not pull in and order after %s: %q / %q", wait, wants, after)
	}
	// Upstream TimeoutStartSec=infinity: without the drop-in a relay
	// whose NTP never answers never starts mgmt.
	k := strings.Index(s, "path: /etc/systemd/system/systemd-time-wait-sync.service.d/")
	if k < 0 {
		t.Fatal("no drop-in bounding systemd-time-wait-sync")
	}
	dropin := s[k:]
	if e := strings.Index(dropin[1:], "- path:"); e > 0 {
		dropin = dropin[:e+1]
	}
	var timeout string
	for _, l := range strings.Split(dropin, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "TimeoutStartSec=") {
			timeout = strings.TrimPrefix(l, "TimeoutStartSec=")
		}
	}
	if timeout == "" || timeout == "infinity" || timeout == "0" {
		t.Errorf("the time-wait-sync drop-in does not bound the wait: TimeoutStartSec=%q", timeout)
	}
	// Not enabled into sysinit.target: that would hold all of boot,
	// sing-box included, on NTP.
	if strings.Contains(s, "enable systemd-time-wait-sync") || strings.Contains(s, "enable --now systemd-time-wait-sync") {
		t.Error("systemd-time-wait-sync is enabled; boot would wait on NTP")
	}
}
