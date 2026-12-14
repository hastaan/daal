// account-audit / account-reclaim — the operator's way out of a
// half-done provision or rotation.
//
// # WHY THIS IS A CLI VERB AND NOT A SCREEN IN THE APP
//
// The decision was made against the failure this exists for, not
// against convenience.
//
//  1. THE APP DOES NOT HAVE THE INPUT. The wizard persists an
//     OperatorRecord only on a SUCCESSFUL provision. The orphan is born
//     in exactly the window where that write never happened — so at the
//     moment the operator needs this most, the app's own database holds
//     nothing about the server that is billing. A screen driven by the
//     app's rows would be blind to the one resource it was opened to
//     find. This verb takes zero records and still works; that is the
//     whole point, and it is not a shape a record-driven UI can take.
//
//  2. THE SCOPE IS THE ACCOUNT, NOT THE RELAY. Every screen in the
//     wizard is scoped to one relay the operator is managing. The audit
//     has to reason about relays it does NOT manage — the sibling
//     running out of the same Hetzner account is the thing most of its
//     guards exist to protect. Putting an account-wide destructive verb
//     inside a per-relay flow invites exactly the mistake the guards
//     are for.
//
//  3. THE OUTPUT IS EVIDENCE, NOT A DASHBOARD. What an operator does
//     with this is cross-check it against the provider console: ids,
//     names, regions, reasons. That is text, it wants to be pasted into
//     a support ticket or a terminal beside `hcloud server list`, and
//     `--json` makes it diffable between runs. A rendered card loses
//     the half that makes it usable.
//
//  4. THE HONEST BLOCKER: the app is the surface the operator actually
//     opens, and a CLI verb they never hear about is a fix nobody runs.
//     That is a real cost and it is not paid here. It is paid by the
//     places that already hand out CLI invocations in their own words —
//     Decommission's floating-IP notice, and the audit's own Hint
//     fields, which name the next command for every finding. Wiring a
//     surface into the app means Farsi and English copy in four files
//     and belongs to whoever owns the UI in this wave, not to a
//     bolted-on panel written blind.
//
// Two verbs rather than one with a --delete flag, deliberately. The
// read-only one and the destructive one should not be one typo apart.
package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"sort"
	"strings"
	"time"

	"daal/publisher/deploy/provider"
)

// stringList collects a repeatable flag.
type stringList []string

func (s *stringList) String() string     { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

// auditorFor resolves an adapter that can enumerate an account.
//
// The type assertion is the whole reason AccountAuditor is optional
// rather than part of Provider: an adapter that cannot enumerate must
// say so, because an empty list from a half-built adapter reads
// exactly like a clean account, and "clean" is the one answer this
// tool must never give by accident.
func auditorFor(providerName, tokenFile string) (provider.AccountAuditor, error) {
	prov, err := buildProviderFn(providerName, tokenFile, false)
	if err != nil {
		return nil, err
	}
	aud, ok := prov.(provider.AccountAuditor)
	if !ok {
		return nil, fmt.Errorf("the %s adapter cannot audit an account yet: it has no way to list every reserved address, "+
			"SSH key and firewall, and reporting \"nothing found\" from an adapter that cannot look would be a lie about "+
			"resources that are still billing. Check the %s console by hand", providerName, providerName)
	}
	return aud, nil
}

// readRecords loads zero or more OperatorRecords.
//
// Zero is supported and is the case this verb was built for: the
// orphan that costs the most is the one whose record was never
// written. A record that will not parse is fatal rather than skipped —
// running the audit while silently ignoring one of the operator's
// relays is how a live relay's resources get classified as unclaimed.
func readRecords(paths []string) ([]*provider.OperatorRecord, error) {
	var out []*provider.OperatorRecord
	for _, p := range paths {
		rec, err := readRecord(p)
		if err != nil {
			return nil, fmt.Errorf("read record-file %s: %w", p, err)
		}
		out = append(out, rec)
	}
	return out, nil
}

func runAccountAudit(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("account-audit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	providerName := fs.String("provider", "hetzner", "cloud provider (hetzner, vultr)")
	tokenFile := fs.String("token-file", "", "API token file")
	asJSON := fs.Bool("json", false, "emit the full audit as JSON instead of prose")
	withServers := fs.Bool("with-servers", false, "also list EVERY server on the account (Daal's or not) with its price, and the paid things attached to nothing; fails (exit 1) when the server list cannot be read")
	var records stringList
	fs.Var(&records, "record-file", "OperatorRecord JSON path (REPEATABLE; optional — the audit works with none)")
	if rc := parseFlags(fs, args); rc >= 0 {
		return rc
	}
	if err := requireAll(stderr, map[string]string{"--token-file": *tokenFile}); err != nil {
		return 2
	}
	recs, err := readRecords(records)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	aud, err := auditorFor(*providerName, *tokenFile)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	var report *provider.AccountAudit
	lister, canList := aud.(provider.AccountServerLister)
	switch {
	case *withServers && canList:
		// One read of the account: the audit and the server list come
		// from the same server-list answer. A server list that cannot
		// be read fails here, with the provider's error text unchanged.
		report, err = lister.AuditAccountWithServers(ctx, recs)
	default:
		report, err = aud.AuditAccount(ctx, recs)
		if err == nil && *withServers {
			// servers_listed stays false (absent on the wire): the
			// caller must not read an empty list as an empty account.
			report.Warnf("servers not listed for this provider")
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "account-audit: %v\n", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintf(stderr, "marshal: %v\n", err)
			return 1
		}
	} else {
		printAudit(stdout, report)
	}
	// Exit 0 either way. This is a read-only report, and a non-zero
	// exit for "you have an orphan" would make it useless in a script
	// that runs it before every provision — which is exactly where it
	// belongs.
	return 0
}

// printAudit renders the report the way an operator reads it: the
// things that cost money and need a human decision first, the
// automatic fixes second, the untouched majority last.
func printAudit(w io.Writer, a *provider.AccountAudit) {
	fmt.Fprintf(w, "account audit — %s — %s\n", a.Provider, a.CheckedAt.Format("2006-01-02 15:04:05 MST"))
	if !a.ServerListComplete {
		fmt.Fprintln(w, "\n  !! the account's server list could not be read.")
		fmt.Fprintln(w, "     Nothing below is proven: \"no server is behind this\" is a claim about that list.")
		fmt.Fprintln(w, "     account-reclaim will refuse until this is fixed.")
	}
	if len(a.Known) > 0 {
		fmt.Fprintln(w, "\nrecords you supplied:")
		for _, k := range a.Known {
			live := k.LiveServerID
			if live == "" {
				live = "(no server by that name)"
			}
			fmt.Fprintf(w, "  %s  record says %q, account says %s\n", k.Relay, k.RecordServerID, live)
			if k.Note != "" {
				fmt.Fprintf(w, "      %s\n", k.Note)
			}
		}
	}

	byVerdict := map[provider.AuditVerdict][]provider.AuditedResource{}
	for _, r := range a.Resources {
		byVerdict[r.Verdict] = append(byVerdict[r.Verdict], r)
	}
	sections := []struct {
		v      provider.AuditVerdict
		header string
	}{
		{provider.VerdictUnclaimed, "NEEDS YOUR DECISION — daal built these, nothing you supplied claims them:"},
		{provider.VerdictUnproven, "COULD NOT BE PROVEN — reported so you can check by hand; nothing will be deleted:"},
		{provider.VerdictOrphan, "PROVEN ORPHANED — `daal-deploy account-reclaim` removes these:"},
		{provider.VerdictInUse, "in use — left alone:"},
	}
	for _, s := range sections {
		rs := byVerdict[s.v]
		if len(rs) == 0 {
			continue
		}
		fmt.Fprintf(w, "\n%s\n", s.header)
		for _, r := range rs {
			bill := ""
			if r.Billing {
				bill = "  [billing]"
			}
			name := r.Name
			if name != "" {
				name = " " + name
			}
			fmt.Fprintf(w, "  %-12s %s%s%s\n", r.Kind, r.ID, name, bill)
			fmt.Fprintf(w, "      %s\n", r.Reason)
			if r.Hint != "" {
				fmt.Fprintf(w, "      -> %s\n", r.Hint)
			}
		}
	}
	if a.ServersListed {
		printServerList(w, a)
	}
	if len(a.Warnings) > 0 {
		fmt.Fprintln(w, "\nwarnings:")
		for _, warn := range a.Warnings {
			fmt.Fprintf(w, "  - %s\n", warn)
		}
	}
	if !a.NeedsAttention() {
		fmt.Fprintln(w, "\nnothing is orphaned and nothing is unaccounted for.")
	}
}

// parseRef turns "kind:id" into a ResourceRef.
func parseRef(s string) (provider.ResourceRef, error) {
	i := strings.Index(s, ":")
	if i <= 0 || i == len(s)-1 {
		return provider.ResourceRef{}, fmt.Errorf("--only %q: want \"<kind>:<id>\", e.g. %q", s, provider.KindFloatingIP+":12345")
	}
	kind := s[:i]
	switch kind {
	case provider.KindFloatingIP, provider.KindSSHKey, provider.KindFirewall, provider.KindServer:
	default:
		return provider.ResourceRef{}, fmt.Errorf("--only %q: unknown kind %q (server, floating-ip, ssh-key, firewall)", s, kind)
	}
	return provider.ResourceRef{Kind: kind, ID: s[i+1:]}, nil
}

func runAccountReclaim(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("account-reclaim", flag.ContinueOnError)
	fs.SetOutput(stderr)
	providerName := fs.String("provider", "hetzner", "cloud provider (hetzner, vultr)")
	tokenFile := fs.String("token-file", "", "API token file")
	asJSON := fs.Bool("json", false, "emit the reclaim report as JSON")
	// --yes and not --force. This deletes cloud resources, and a verb
	// that deletes must not be reachable by a bare invocation that
	// looks like the read-only one with a typo in it.
	yes := fs.Bool("yes", false, "actually delete; without it this prints what WOULD be reclaimed and stops")
	includeServers := fs.Bool("include-unclaimed-servers", false, "also delete a SERVER, but only one named with --only server:<id> that carries both of Daal's ownership labels, has the derived name, and that no --record-file claims; its firewall, one-shot keys and unrecorded reserved addresses go with it")
	var records stringList
	var only stringList
	fs.Var(&records, "record-file", "OperatorRecord JSON path (REPEATABLE; a record protects everything it names)")
	fs.Var(&only, "only", "restrict to \"<kind>:<id>\" (REPEATABLE); default is every proven orphan")
	if rc := parseFlags(fs, args); rc >= 0 {
		return rc
	}
	if err := requireAll(stderr, map[string]string{"--token-file": *tokenFile}); err != nil {
		return 2
	}
	refs := make([]provider.ResourceRef, 0, len(only))
	for _, s := range only {
		r, err := parseRef(s)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		refs = append(refs, r)
	}
	recs, err := readRecords(records)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	aud, err := auditorFor(*providerName, *tokenFile)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	// Dry run first, always, and it is the DEFAULT. The audit is cheap
	// and read-only, so there is no reason an operator should ever
	// have to run the destructive verb to find out what it would do.
	if !*yes {
		report, err := aud.AuditAccount(ctx, recs)
		if err != nil {
			fmt.Fprintf(stderr, "account-reclaim: %v\n", err)
			return 1
		}
		printReclaimPlan(stdout, report, refs)
		return 0
	}

	var rep *provider.ReclaimReport
	if sr, ok := aud.(provider.ServerReclaimer); ok {
		rep, err = sr.ReclaimOrphansWithOpts(ctx, recs, refs, provider.ReclaimOpts{IncludeUnclaimedServers: *includeServers})
	} else {
		rep, err = aud.ReclaimOrphans(ctx, recs, refs)
		if *includeServers && rep != nil {
			// An adapter that cannot reclaim servers says so per server.
			for i, o := range rep.Outcomes {
				if o.Kind == provider.KindServer && !o.Deleted {
					rep.Outcomes[i].Code = provider.ReclaimKeptUnsupported
				}
			}
		}
	}
	if err != nil {
		if *asJSON && rep != nil {
			// The app still gets one outcome per item it asked about
			// (kept_list_unreadable when the server list was unreadable).
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(rep)
		}
		// The report still prints: a refusal that names what it
		// refused is more useful than an error alone.
		printReclaim(stderr, rep)
		fmt.Fprintf(stderr, "account-reclaim: %v\n", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "marshal: %v\n", err)
			return 1
		}
		return 0
	}
	printReclaim(stdout, rep)
	// A refusal is not a failure of this command — it is the command
	// working. Exit 0, and let the report say what survived.
	return 0
}

func printReclaimPlan(w io.Writer, a *provider.AccountAudit, only []provider.ResourceRef) {
	want := map[provider.ResourceRef]bool{}
	for _, r := range only {
		want[r] = true
	}
	var plan []provider.AuditedResource
	for _, r := range a.Resources {
		if !r.Reclaimable {
			continue
		}
		if len(want) > 0 && !want[r.Ref()] {
			continue
		}
		plan = append(plan, r)
	}
	sort.SliceStable(plan, func(i, j int) bool { return plan[i].Kind < plan[j].Kind })
	if !a.ServerListComplete {
		fmt.Fprintln(w, "the account's server list could not be read, so nothing can be proven orphaned.")
		fmt.Fprintln(w, "account-reclaim would refuse. Fix API access and re-run `daal-deploy account-audit`.")
		return
	}
	if len(plan) == 0 {
		fmt.Fprintln(w, "nothing is provably orphaned; --yes would delete nothing.")
		fmt.Fprintln(w, "run `daal-deploy account-audit` to see what was left alone and why.")
		return
	}
	fmt.Fprintf(w, "would delete %d resource(s). Re-run with --yes to do it:\n\n", len(plan))
	for _, r := range plan {
		fmt.Fprintf(w, "  %-12s %s %s\n      %s\n", r.Kind, r.ID, r.Name, r.Reason)
	}
	fmt.Fprintln(w, "\nnothing else is touched. Servers are never deleted by this verb unless --include-unclaimed-servers is given and --only server:<id> names one.")
}

func printReclaim(w io.Writer, rep *provider.ReclaimReport) {
	if rep == nil {
		return
	}
	deleted := rep.Deleted()
	fmt.Fprintf(w, "account reclaim — %s — %d deleted, %d left alone\n", rep.Provider, deleted, len(rep.Outcomes)-deleted)
	for _, o := range rep.Outcomes {
		mark := "kept "
		if o.Deleted {
			mark = "gone "
		}
		fmt.Fprintf(w, "  %s %-12s %s %s\n      %s\n", mark, o.Kind, o.ID, o.Name, o.Reason)
	}
	for _, warn := range rep.Warnings {
		fmt.Fprintf(w, "  ! %s\n", warn)
	}
}

// printServerList renders --with-servers: every server, then the paid
// leftovers. Prices are monthly, in the account's currency; "?" is a
// price this tool could not read, never a zero.
func printServerList(w io.Writer, a *provider.AccountAudit) {
	fmt.Fprintf(w, "\nservers on the account (%d), monthly %s:\n", len(a.Servers), a.Currency)
	for _, s := range a.Servers {
		price := centsText(s.MonthlyCents)
		if s.MonthlyCents != nil && !s.PriceKnown {
			price = "at least " + price
		}
		claim := "no record you supplied claims it"
		if s.Claim != nil {
			claim = fmt.Sprintf("claimed by record %d (by %s)", s.Claim.RecordIndex, s.Claim.By)
		}
		fmt.Fprintf(w, "  %-10s %s  %s  %s  %s  %s\n      %s\n", s.ID, s.Name, s.Location, s.PublicIP, s.Status, price, claim)
	}
	if len(a.Leftovers) > 0 || !a.LeftoversComplete {
		fmt.Fprintln(w, "\npaid, attached to nothing (remove in the hosting console):")
		for _, l := range a.Leftovers {
			fmt.Fprintf(w, "  %-12s %s %s %s  %s\n", l.Kind, l.ID, l.Name, l.Address, centsText(l.MonthlyCents))
		}
		if !a.LeftoversComplete {
			fmt.Fprintln(w, "  (incomplete: a list could not be read; see warnings)")
		}
	}
}

func centsText(c *int64) string {
	if c == nil {
		return "?"
	}
	return fmt.Sprintf("%d.%02d", *c/100, *c%100)
}

// runAccountDeleteServer is account-delete-server: delete ONE server a
// person picked on the app's Servers page, Daal's or not.
//
//	daal-deploy account-delete-server --provider hetzner|vultr --token-file F
//	  [--record-file R]...
//	  --server-id ID --expect-name N --expect-created RFC3339 [--expect-ipv4 IP]
//	  [--claim-server-id X]... [--claim-ip X]...
//	  --yes [--json]
//
// A separate verb from account-reclaim on purpose: reclaim deletes what
// it PROVED orphaned; this deletes what a PERSON named, after checking
// at the moment of the delete that it is still the server they saw and
// that nothing they hold claims it (provider.AccountServerDeleter).
//
// Exit codes: 2 for a flag error (an empty --server-id, --expect-name or
// --expect-created, a time that is not RFC3339, a bad --expect-ipv4, no
// --yes); 1 only when the token or a record cannot be read; 0 otherwise.
// Every refusal is exit 0 with its outcome in the report, so the caller
// reads one closed set of codes and never parses an error text.
func runAccountDeleteServer(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("account-delete-server", flag.ContinueOnError)
	fs.SetOutput(stderr)
	providerName := fs.String("provider", "hetzner", "cloud provider (hetzner, vultr)")
	tokenFile := fs.String("token-file", "", "API token file")
	asJSON := fs.Bool("json", false, "emit the report as JSON")
	yes := fs.Bool("yes", false, "required: this deletes a server")
	serverID := fs.String("server-id", "", "the server to delete")
	expectName := fs.String("expect-name", "", "the server's name as you saw it")
	expectCreated := fs.String("expect-created", "", "the server's created time as you saw it (RFC3339; compared to the second)")
	expectIPv4 := fs.String("expect-ipv4", "", "the server's public IPv4 as you saw it (optional)")
	var records, claimIDs, claimIPs stringList
	fs.Var(&records, "record-file", "OperatorRecord JSON path (REPEATABLE; a record protects every server it claims)")
	fs.Var(&claimIDs, "claim-server-id", "a server id this device holds as its own (REPEATABLE); that server is refused")
	fs.Var(&claimIPs, "claim-ip", "an address this device holds as its own (REPEATABLE); a server on it is refused")
	if rc := parseFlags(fs, args); rc >= 0 {
		return rc
	}
	if err := requireAll(stderr, map[string]string{
		"--token-file":     *tokenFile,
		"--server-id":      strings.TrimSpace(*serverID),
		"--expect-name":    *expectName,
		"--expect-created": strings.TrimSpace(*expectCreated),
	}); err != nil {
		return 2
	}
	created, err := time.Parse(time.RFC3339, strings.TrimSpace(*expectCreated))
	if err != nil {
		fmt.Fprintf(stderr, "--expect-created %q: want an RFC3339 time, e.g. 2026-11-19T10:02:11Z\n", *expectCreated)
		return 2
	}
	ipv4 := strings.TrimSpace(*expectIPv4)
	if ipv4 != "" {
		ip := net.ParseIP(ipv4).To4()
		if ip == nil {
			fmt.Fprintf(stderr, "--expect-ipv4 %q: not an IPv4 address\n", *expectIPv4)
			return 2
		}
		ipv4 = ip.String()
	}
	if !*yes {
		fmt.Fprintln(stderr, "account-delete-server deletes a server: add --yes to do it")
		return 2
	}
	recs, err := readRecords(records)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	pick := provider.ServerDeletePick{
		ID: strings.TrimSpace(*serverID), ExpectName: *expectName, ExpectCreated: created, ExpectIPv4: ipv4,
		ClaimServerIDs: claimIDs, ClaimIPs: claimIPs,
	}

	prov, err := buildProviderFn(*providerName, *tokenFile, false)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	var rep *provider.ReclaimReport
	if del, ok := prov.(provider.AccountServerDeleter); ok {
		rep, err = del.DeleteAccountServer(ctx, recs, pick)
		if err != nil {
			// The adapters report every refusal as an outcome; an
			// error here is one they did not foresee. Still a refusal:
			// nothing is proven deleted.
			rep = provider.NewReclaimReport(*providerName)
			rep.Add(provider.ReclaimOutcome{Kind: provider.KindServer, ID: pick.ID, Name: pick.ExpectName,
				Code: provider.ReclaimKeptListUnreadable, Reason: fmt.Sprintf("refused: %v", err)})
		}
	} else {
		rep = provider.NewReclaimReport(*providerName)
		rep.Add(provider.ReclaimOutcome{Kind: provider.KindServer, ID: pick.ID, Name: pick.ExpectName,
			Code:   provider.ReclaimKeptUnsupported,
			Reason: "refused: the " + *providerName + " adapter cannot delete a server from the account list"})
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "marshal: %v\n", err)
			return 1
		}
		return 0
	}
	printReclaim(stdout, rep)
	return 0
}
