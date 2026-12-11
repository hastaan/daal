package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func init() { Ops["journal"] = opJournal }

// opJournal: after people connected, the relay keeps no client address
// and no destination in its logs (wave 3 RELAY-LOGS, design note 7.2;
// gate line "the journal holds no client address after a connect").
//
// Run it LAST in --ops: by then every family under test has carried a
// verified fetch through the relay (the matrix), and every op before it
// added its own sessions. On a real relay the services' output goes to
// the journal; here the systemctl shim writes each unit's stdout and
// stderr to /var/log/wb-units/<unit>.log on the box, so the whole of
// the box's /var/log is what is read (the services' output, cloud-init's
// own log, and anything else written there).
//
//	journal.no_client_address     the phone's address (198.51.100.2)
//	                              appears in no log file on the box
//	journal.no_destination        neither do the addresses the phone
//	                              reached through the relay: the blocked
//	                              site and the two public resolvers
//	journal.singbox_level_fatal   the live sing-box config logs at fatal
//	                              (error still names client addresses).
//	                              Judged on a box the rig built from
//	                              relay-v1.7.0 or the tree, which heals
//	                              the level on every rewrite; recorded
//	                              on an older one, which runs what the
//	                              first-boot file wrote
//	journal.journald_volatile     the first-boot file kept the journal in
//	                              memory, small and short-lived
//	                              (Storage=volatile, a size and age cap,
//	                              no forwarding to syslog; on a new box
//	                              also MaxFileSec=1day, without which the
//	                              age cap does not bite)
//
// How it fails: a relay whose sing-box logs at info writes, for every
// connection, the phone's address ("inbound connection from
// 198.51.100.2:…") and where it went ("outbound connection to
// 192.0.2.80:80"). Seen on 2026-12-09 with the first-boot log level set
// back to info by a build overlay (scratch, not the tree), on the pinned
// relay-v1.6.0 daemons, which do not heal the level: no_client_address
// and no_destination both red.
func opJournal(rc *RunCtx) {
	const phase = "op:journal"
	t0 := time.Now()
	box := rc.P.Box(rc.Rec.ServerID)
	logs := filepath.Join(box, "rootfs", "var", "log")
	type hit struct {
		File  string `json:"file"`
		Count int    `json:"count"`
	}
	scan := func(needles []string) ([]hit, int) {
		var hits []hit
		files := 0
		_ = filepath.WalkDir(logs, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !d.Type().IsRegular() {
				return nil
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			files++
			n := 0
			for _, s := range needles {
				n += strings.Count(string(body), s)
			}
			if n > 0 {
				rel, _ := filepath.Rel(logs, path)
				hits = append(hits, hit{File: "/var/log/" + rel, Count: n})
			}
			return nil
		})
		sort.Slice(hits, func(i, j int) bool { return hits[i].File < hits[j].File })
		return hits, files
	}
	clientHits, files := scan([]string{ClientIP})
	if files == 0 {
		rc.R.Add("", phase, "journal.no_client_address", Pass, Fail, "nothing to read under the box's /var/log: the check would prove nothing", map[string]any{"dir": logs}, t0)
		return
	}
	rc.R.Add("", phase, "journal.no_client_address", Pass, got(len(clientHits) == 0, Pass, Fail),
		got(len(clientHits) == 0, "", fmt.Sprintf("the phone's address is in %d log file(s) on the relay", len(clientHits))),
		map[string]any{"files_read": files, "found_in": clientHits}, t0)
	dests := []string{TargetIP, PublicDNS1, PublicDNS2}
	destHits, _ := scan(dests)
	rc.R.Add("", phase, "journal.no_destination", Pass, got(len(destHits) == 0, Pass, Fail),
		got(len(destHits) == 0, "", fmt.Sprintf("an address the phone reached through the relay is in %d log file(s)", len(destHits))),
		map[string]any{"looked_for": dests, "found_in": destHits}, t0)

	// The live sing-box config's log level.
	var doc struct {
		Log *struct {
			Level     string `json:"level"`
			Disabled  bool   `json:"disabled"`
			Timestamp *bool  `json:"timestamp"`
		} `json:"log"`
	}
	_ = json.Unmarshal([]byte(rc.BoxSingboxConfig()), &doc)
	level := "(no log block: sing-box's default, info)"
	quiet := false
	if doc.Log != nil {
		level = doc.Log.Level
		quiet = doc.Log.Disabled || doc.Log.Level == "fatal" || doc.Log.Level == "panic"
	}
	ev := map[string]any{"level": level, "relay_release": rc.identity.RelayRelease, "box": rc.box.String()}
	if !rc.box.New() {
		rc.R.Add("", phase, "journal.singbox_level_fatal", Skipped, Skipped,
			rc.box.notJudged()+"; it keeps whatever level the first-boot file wrote: "+level, ev, t0)
	} else {
		rc.R.Add("", phase, "journal.singbox_level_fatal", Pass, got(quiet, Pass, Fail), got(quiet, "", "sing-box logs at "+level), ev, t0)
	}

	// The journal settings the first-boot file wrote (the rig runs no
	// journald, so the file is what can be checked).
	conf, err := rc.BoxFile("systemd/journald.conf.d/50-daal.conf")
	ok, why, evJ := journaldConfVerdict(conf, err, rc.box.New())
	rc.R.Add("", phase, "journal.journald_volatile", Pass, got(ok, Pass, Fail), why, evJ, t0)
}

// journaldMustHave are the lines every first-boot journald drop-in has
// carried since the journal was kept in memory.
var journaldMustHave = []string{"Storage=volatile", "RuntimeMaxUse=", "MaxRetentionSec=", "ForwardToSyslog=no"}

// journaldNewMustHave is judged on a new box only (RIG-JOURNAL-MAXFILESEC,
// reviews RR-2, RR-RIG4): journald deletes whole files, so without
// MaxFileSec=1day a quiet relay keeps one file, and everything in it,
// past MaxRetentionSec. The template writes it; a template that loses it
// must turn this red.
var journaldNewMustHave = []string{"MaxFileSec=1day"}

// journaldConfVerdict judges the drop-in's text. newBox: the box was
// built from this tree or a staged release (BoxRelease.New); on an older
// box a missing new line is recorded in the evidence, not judged.
func journaldConfVerdict(conf string, readErr error, newBox bool) (ok bool, why string, ev map[string]any) {
	if readErr != nil {
		return false, "the box has no /etc/systemd/journald.conf.d/50-daal.conf", nil
	}
	var missing, missingNew []string
	for _, l := range journaldMustHave {
		if !strings.Contains(conf, l) {
			missing = append(missing, l)
		}
	}
	for _, l := range journaldNewMustHave {
		if !strings.Contains(conf, l) {
			missingNew = append(missingNew, l)
		}
	}
	if newBox {
		missing = append(missing, missingNew...)
	} else if len(missingNew) > 0 {
		ev = map[string]any{"not_judged_missing": missingNew}
	}
	if len(missing) > 0 {
		return false, "journald.conf.d/50-daal.conf lacks " + strings.Join(missing, ", "), ev
	}
	return true, "", ev
}
