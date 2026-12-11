package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// RIG-JOURNAL-MAXFILESEC: the template's drop-in, and the same without
// MaxFileSec, on a new and on an older box.
func TestJournaldConfVerdict(t *testing.T) {
	full := "[Journal]\nStorage=volatile\nRuntimeMaxUse=16M\nMaxRetentionSec=1day\nMaxFileSec=1day\nForwardToSyslog=no\n"
	noFileSec := strings.Replace(full, "MaxFileSec=1day\n", "", 1)
	for _, c := range []struct {
		name   string
		conf   string
		err    error
		newBox bool
		ok     bool
	}{
		{"template, new box", full, nil, true, true},
		{"no MaxFileSec, new box", noFileSec, nil, true, false},
		{"no MaxFileSec, older box", noFileSec, nil, false, true},
		{"no Storage, older box", strings.Replace(full, "Storage=volatile\n", "", 1), nil, false, false},
		{"no file", "", errors.New("missing"), true, false},
	} {
		ok, why, ev := journaldConfVerdict(c.conf, c.err, c.newBox)
		if ok != c.ok {
			t.Errorf("%s: ok=%v why=%q, want %v", c.name, ok, why, c.ok)
		}
		if c.name == "no MaxFileSec, new box" && !strings.Contains(why, "MaxFileSec=1day") {
			t.Errorf("%s: the reason does not name the line: %q", c.name, why)
		}
		if c.name == "no MaxFileSec, older box" && ev == nil {
			t.Errorf("%s: the missing line is not recorded", c.name)
		}
	}
}

// The template really writes what the rig asks of a new box.
func TestJournaldMustHaveMatchesTheTemplate(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "publisher", "deploy", "cloudinit", "v2.yaml.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	b := string(raw)
	for _, l := range append(append([]string{}, journaldMustHave...), journaldNewMustHave...) {
		if !strings.Contains(b, l) {
			t.Errorf("v2.yaml.tmpl does not write %q", l)
		}
	}
}
