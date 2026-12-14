# Server visibility: every server on the account, the Servers page, deleting servers not on this phone

Build spec, v1, 2026-12-13. Merges DESIGN minimal and DESIGN safety-first and applies the critique.
Repo: `/home/nima/Projects/daal`. Paths below are repo-relative. Abbreviations:
- **GO** = `publisher/deploy`
- **WZ** = `client-shell/tauri/daal-wizard/src`
- **TA** = `client-shell/tauri/src-tauri/src/lib.rs`
- **UI** = `client-ui/src`
- **CS** = `client-shared/i18n`

Line numbers were taken from the tree on 2026-12-13 and have shifted since; find every anchor by its symbol name.

**Status (2026-12-13):** built on branch `feat/server-visibility` in the order G1-G4, R1-R4, strings, U1-U5, docs (the build's work order is not kept here). The engine `.so` rebuild (W5) and the phone rows of §11 (also in `docs/phone-checklist.md`, section "Server visibility (SV)") are separate steps. Persian strings went in as English stand-ins marked NEEDS-FABLE; their reviewed Persian is now written (2026-12-14, §7).

---

## 0. Owner request (approved 2026-12-13)

Owner's words on the shape: "yes, that shape is good, allow delete with a warning".

1. **New relay → "Use a server I already own"** lists EVERY server on the hosting account. Each server carries one of three labels:
   - **"<relay name> on this phone".** Picking it warns that the relay stops and everyone on it loses the connection. It then offers two choices:
     - "Rebuild <relay>": keeps its people and re-issues their files.
     - "Start fresh".
   - **"Made by Daal, not on this phone".** Probably from another phone or the desktop. The warning says it may be in use elsewhere.
   - **"Not made by Daal".** The warning says it will be wiped.

   Today `list_existing_servers` (WZ/commands.rs ~1052) HIDES servers that a relay on this phone uses (PB-26), and shows all other servers without a label.
2. **Accounts → a "Servers" page.** It shows every server on each hosting account with:
   - location, monthly price and created date;
   - which relay on this phone uses it, or "not on this phone";
   - leftover paid resources (floating/primary IPs, volumes);
   - the monthly total at the top.

   Servers NOT used by a relay on this phone can be DELETED from this page, with a warning and a confirm step. A server used by a relay on this phone keeps its existing delete path, the relay's Danger zone.
3. **Publisher page reminder.** The line "N servers not on this phone · €X/month" appears when such servers exist. It is checked at most once a day, and tapping it opens the Servers page.

Constraints:
- New Persian text waits for a later native-quality pass. Ship English, with the Farsi placeholders clearly marked.
- App screen text stays minimal (`docs/style/screen-text.md`).
- Reuse what exists: account-audit, `list_servers`, the ownership labels, and the decommission and reclaim code.

---

## 1. Decisions (what this spec settles)

| # | Decision | Source |
|---|---|---|
| D1 | **Safety-first is the base.** The backend decides at press time and never trusts a list the UI rendered. | safety-first |
| D2 | **One read per account:** `account-audit --with-servers`. It returns the existing audit resources **and** servers and leftovers from ONE `ServerList` snapshot, so there is one CLI call per account. | minimal, plus the critique |
| D3 | **A separate, narrow delete verb `account-delete-server`** with `--expect-*` fingerprints and `--claim-*` protections. `account-reclaim` is not widened. | safety-first |
| D4 | **One delete UI.** The `AccountCheckSheet` is folded into the Servers page and deleted. `account_cleanup` rejects the `server` kind; it stays the path for free leftovers and Daal-proven orphan floating IPs. Nothing is pre-ticked. | minimal, plus the critique |
| D5 | **`daal-uses` label (Hetzner).** It is written by `rebuild_yours`, fail-closed. `Decommission`, `Reprovision` and reclaim refuse when `daal-uses` is set and differs from the record's derived name. | safety-first §3.3, plus critique A6 |
| D6 | **Start fresh is atomic and happens at Build.** `provision_run` gets `take_over_from`. It takes X's lock, checks X's journal, re-reads X, refuses if X has extras, writes the draft's claim on S into the draft journal, then forgets X, then provisions. | critique A1 and A2 |
| D7 | **"Rebuild <relay>" hands off** to relay X's page, which opens the Danger zone on a new "Same place" rebuild (rung **L2**: same region, new server, same credentials). The draft is discarded only if its journal holds no live objects. | merged; critique A4 and D1 |
| D8 | **Rule 0.** A server in the draft's own journal is `this_setup`: it can be picked silently and never gets a warning. | safety-first; critique A3 |
| D9 | **A server id found only in a provisioned relay's journal** is `here_spare` ("Left from {relay}'s setup"). It cannot be picked or deleted; a chevron opens the relay. | critique A5 |
| D10 | **Accounts merge when their server-id sets intersect.** Hetzner and Vultr ids are global, so overlap means the same project. | minimal; critique B |
| D11 | **Unmarked delete** removes the server **plus** its `daal-relay-<id>` firewall (through `FirewallDeleteForServer`, which already refuses a shared firewall). It deletes no keys and no IPs. | minimal; critique B |
| D12 | **Reminder storage** is a DB table (`V023`). It is checked at most once every 24 h by the backend. It is suppressed when any account is incomplete, errored or has an old helper. It is acknowledged by opening the Servers page, with no extra Hide control. The cache is cleared on restore, connect/disconnect, take-over, relay remove and server delete. | merged; critique A7, D2 |
| D13 | **Unknown prices.** The reminder shows the count without money. The page total reads "At least …". | judgement (owner Q3) |
| D14 | **Vultr.** Its servers are listed on the Servers page and are deletable there. They cannot be picked in the wizard: the provider refuses `--existing-server-id`, so the wizard hides the section. | safety-first; critique C |
| D15 | **Leftovers.** Primary IPs, volumes, unlabelled floating IPs and Vultr reserved IPs/blocks are shown with their price but cannot be deleted in v1. Daal-proven orphans (floating IPs, keys, firewalls) keep the `account_cleanup` path. | both |
| D16 | **No `armAfterMs`.** Five per-provider error lines collapse into one, with the reason in Details. The confirm title names the server. | critique B |
| D17 | **Fix `Location` before `Datacenter` first.** It is a possible live bug: hcloud-go removes `Server.Datacenter` after 1 July 2026. | both |

---

## 2. Safety rules (every path; reviewers check against these)

- **S1. Fresh reads at press time.** Every destructive call:
  - re-reads the DB rows and journals;
  - takes the relevant locks;
  - re-reads the server from the provider;
  - compares id, name, created time (to the second) and IPv4 with what the person saw.
- **S2. "On this phone" comes from local facts first,** in this order: record id, journal id, address, then label against a local derived name. A wrong "on this phone" only ever blocks.
  - An address is not proof on its own: a hosting company hands a deleted server's IPv4 to the next server anyone rents. The address rule is narrowed in §3.2 rule 5 (2026-12-14).
- **S3. Conditions for "deletable".** All of these must hold:
  - the server list was read in full;
  - the server is not on this phone;
  - it is not delete-protected;
  - its status is not `deleting`;
  - no setup journal on that provider is locked;
  - no relay lock is held;
  - the provider is hetzner or vultr.
- **S4. One server delete at a time per app.** A static mutex `try_lock` returns `E_BUSY` otherwise. There is no optimistic removal: the page re-lists after every delete.
- **S5. Partial reads.** A partial read never shows "0 servers", never offers Delete, never shows a total, and never feeds the reminder.
- **S6. Money.**
  - Totals are kept per currency (EUR for Hetzner, USD for Vultr).
  - Amounts are integer cents parsed from decimal strings, rounded half up, never through floats for Hetzner.
  - An unknown price is shown as unknown.
- **S7. Sweeps.**
  - Only a Daal-proven server gets the firewall + one-shot keys + labelled floating IPs sweep.
  - An unmarked server gets server + `daal-relay-<id>` firewall only.
- **S8. The Daal-proven rule is shared.** It lives in one place per adapter: `provablyDaal(s)` = both labels (`managed-by=daal-deploy`, `daal-relay`), `daal-relay == name`, the name has the derived shape, and `daal-uses` is empty or equal to the name.
  - `reclaimServer`, `account-delete-server` and the list's `provable` flag all call it.

---

## 3. Places: classification (Rust policy, Go facts)

### 3.1 LocalClaims

Built fresh on every call by `servers::local_claims(ctx, provider, draft_op: Option<i64>)`.

**Rows considered:** every operator row whose status is not `decommissioned` and whose `cloud_provider == provider`.

**Maps it builds:**
- **`by_record_id: id -> row_id`.** Source: the record's `server_id`.
- **`by_journal_id: id -> row_id`.** Sources from `provision_journal::read(row)`: `servers[*].id` (all origins) and `last_begin.existing_server_id`.
- **`by_ip: ip -> row_id`.** Sources: the record's `public_ip` and `server_ipv4`.
- **`by_ip_unnamed: ip -> row_id`.** The same, only for records whose `server_id` is empty (older records, setups that never wrote one).
- **`fips_here: set<floating_ip_id>`.** Sources:
  - the record's `floating_ip_id`;
  - the record's `standby.floating_ip_id`;
  - `addons::list(ctx, row)` → `provider_ids.floating_ip_id`.
- **`journal_locked: bool`.** True if any of these rows has `provision_journal::is_locked`.
- **`draft_ids: set<id>`.** Ids from the **draft's** journal: `servers[*].id` plus `last_begin.existing_server_id`. Only when `draft_op` is `Some`.

**The draft row** (`draft_op`) is excluded from the maps above and contributes only `draft_ids`.

**`by_relay`** is not computed in Rust. It comes from Go: the server's `claim.by == "relay"` with `record_index`, which is mapped back to a row through the staged-records index (see §5.3).

### 3.2 Place per server (first match wins)

| # | Condition | `place` | `relay_id` | `can_delete` | `can_pick` (wizard) |
|---|---|---|---|---|---|
| 0 | id ∈ `draft_ids` (wizard only) | `this_setup` | draft | no | yes, silent (no sheet) |
| 1 | `by_record_id` hits R, and R is `pre-provision` | `here_setup` | R | no | no |
| 2 | `by_record_id` hits R (any other status) | `here` (`match_by="id"`) | R | no | yes, through the "here" sheet |
| 3 | `by_journal_id` hits R, and R is `pre-provision` or its journal is locked | `here_setup` | R | no | no |
| 4 | `by_journal_id` hits R (provisioned) | `here_spare` | R | no | no |
| 5 | `public_ip` ∈ `by_ip_unnamed` → R; or `public_ip` ∈ `by_ip` → R and the server **may be R's** (see below) | `here` (`match_by="address"`), or `here_setup` if R is pre-provision | R | no | "here" sheet, Start fresh hidden |
| 6 | Go `claim.by=="relay"` → R, and (R is pre-provision, or R's record `server_id` is empty) | `here_setup` | R | no | no |
| 7 | Go `claim.by=="relay"` → R, and R's record names another id | `spare` | R | yes | yes, through the "elsewhere" sheet |
| 8 | status `deleting` | `deleting` | — | no | no |
| 9 | `daal_marked` or `daal_uses != ""` or `derived_name` | `daal_elsewhere` | — | yes | yes, through the "elsewhere" sheet |
| 10 | otherwise | `not_daal` | — | yes | yes, through the "not Daal" sheet |
| — | old helper (no `--with-servers`), not matched by rules 0-5 | `unknown` | — | no | yes, through the "elsewhere" sheet |

**Rule 5, the address (2026-12-14 phone walk).** Relay RT-FTT's record named server 180429147, deleted at Hetzner the day before. A plain server "plain-c" rented on the same account got its old IPv4. The address alone made plain-c "RT-FTT on this phone": not deletable, its cost on RT-FTT, refused by the wizard. An address therefore claims a server only when it cannot be an address the hosting company recycled:
- the record names no `server_id` of its own (`by_ip_unnamed`); or
- the server **may be the record's**: `ipv4_kept` (its IPv4 was on the account before it: a Hetzner primary IPv4 created more than 10 minutes before the server, which a person moved there, or a Vultr reserved IP; unknown counts as kept, and so does a Hetzner public IPv4 with no primary-IP id), or it carries a Daal mark (`daal_marked`, `daal_uses != ""` or `derived_name`) **that does not name another relay**: when the record has a derived name, the effective relay label (`daal_uses`, else `daal_relay`) must be it, or with no label the server's name must be. A server labelled or named for another relay (one built from another device on the same account, which got the address next) is that relay's: `daal_elsewhere`, not this record's (review of the rule 5 fix, 2026-12-14).

A record whose own `server_id` is still on the account is matched by rule 2 for that server; a different server at its address is not it, unless it carries a mark for that record's relay. Otherwise the address is ignored and the server goes on to the later rules, so plain-c is `not_daal` and deletable with the usual warning. With an old helper (no marks) the address still claims. The cases the address rule was kept for still claim: records without a server id, a server replaced at the hosting company with its name and labels (PA-3), and a server put on the relay's kept address by hand. The helper's `claim` and `account-delete-server` apply the same rule (`ListedServer.AddressMayClaimFor`, `provider.AddressClaim`); the app's `classify` applies it as `address_may_claim_for`.

**Overrides:**
- `delete_protected` → `can_delete = false`; the row shows `pub.servers.protected`.
- `rebuild_protected` → `can_pick = false`.
- provider `vultr` → `can_pick = false` (see D14).
- `can_delete` also requires the account to be `complete`, `servers_listed`, and `!busy` (S3). `busy` = `journal_locked`, or `relay_lock::held_by_other` for any row on that provider.

**`start_fresh_ok`** (only meaningful for `here`) = `match_by == "id"` && R's status is `provisioned` && `!has_extras(R)`. The UI uses `fresh_blocked: "" | "address" | "extras" | "status"` to pick its line.

**`has_extras(R)`** is true if any of these hold:
- R's record `floating_ip_id` is non-empty;
- `addons::list(ctx,R)` has any row that is not removed (standby, CDN front, anything else);
- the sources that build `OperatorSummary.unreleased_addresses` / `kept_addresses` in `list_operators` are non-empty for R.

Factor that last check into a `fn relay_has_extras(ctx, R) -> Result<bool>` in WZ/commands.rs, beside the code that fills those two summary fields, and reuse it.

**`not_here`** (reminder and totals) = places `daal_elsewhere`, `not_daal`, `spare`. It excludes `unknown`; with an old helper the reminder is suppressed anyway.

**Leftover places:**
- `here`: its id ∈ `fips_here`, or a local record names it.
- `daal_elsewhere`: it carries Daal labels.
- `not_daal`: otherwise.

They are never deletable from the page in v1, except Daal-proven orphans (§6.2.6).

---

## 4. Go (daal-deploy)

### 4.1 Commit G1: Location fix and `ServerInfo` growth

**Location fix:**
- In `GO/providers/hetzner/live_client.go`, `serverInfoFromHcloud` (~1212) and `ListingClient.ListServers` (~1353): the region is `s.Location.Name`, falling back to `s.Datacenter.Location.Name` when `s.Location == nil`.
- The same fix applies anywhere else `Datacenter.Location` is read. Grep `Datacenter` in `providers/hetzner`.

**New `ServerInfo` fields** (`GO/providers/hetzner/client.go` ~291), filled in `serverInfoFromHcloud`. The existing `Labels` stays.

```go
Created          time.Time
Location         string   // same value as Region
TypeMonthlyGross string   // s.ServerType.Pricings[Location==loc].Monthly.Gross ("" if none)
Currency         string   // "EUR"
BackupsOn        bool     // s.BackupWindow != ""
PrimaryIPv4ID    string   // s.PublicNet.IPv4.ID as string, "" if 0
DeleteProtected  bool     // s.Protection.Delete
RebuildProtected bool     // s.Protection.Rebuild
VolumeIDs        []string
VolumeSizesGB    []int    // parallel to VolumeIDs, if available on the object (else filled from Volume.All in 4.2)
FloatingIPIDs    []string // from s.PublicNet.FloatingIPs
```

**Vultr** (`GO/providers/vultr/live_client.go`):
- `wireInstance` (~201) gains `DateCreated string \`json:"date_created"\``, `Plan string \`json:"plan"\`` (if not already present) and `Backups string \`json:"backups"\``.
- `InstanceInfo` gains `Created time.Time` (RFC3339 parse; zero on parse error) and `BackupsOn bool` (`backups == "enabled"`).

**Shared predicate:**
- `func provablyDaal(name string, labels map[string]string) bool`: one in `hetzner/` and one in `vultr/` (the Vultr version reads the tags map), implementing S8.
- Refactor `hetzner/reclaim_server.go` (~66) and `vultr/reclaim_server.go` to call it. Behaviour does not change, except that a mismatched `daal-uses` now refuses; that is G4, so G1 lands the predicate without the `daal-uses` clause and G4 adds it.

**Tests (G1):**
- `TestServerInfo_LocationPreferredOverDatacenter`
- `TestServerInfo_OnlyDatacenter_StillGivesRegion`
- `TestServerInfo_CreatedPricesProtection`
- `TestProvablyDaal_Table`: one table shared by `reclaim_server_test.go` and the list test. Cases: both labels plus derived name; missing managed-by; relay ≠ name; non-derived name; no labels.

### 4.2 Commit G2: `account-audit --with-servers`

**CLI.** `GO/cli/cli_account.go` `runAccountAudit` (~105) gains the bool flag `--with-servers`. With the flag:
- If the adapter implements `provider.AccountServerLister`, call it.
- Otherwise, call the plain audit, add the warning `"servers not listed for this provider"`, and leave `servers_listed=false`.

**Interface** (`GO/provider/audit.go`):
```go
type AccountServerLister interface {
    AuditAccountWithServers(ctx context.Context, records []OperatorRecord) (*AccountAudit, error)
}
```

**Implementation rule.** The audit's existing single `ServerList` call is reused. `auditServers` and the server rows MUST read the same slice. Refactor `AuditAccount` into `auditAccount(ctx, records, withServers bool)`.

**New `AccountAudit` fields** (all `omitempty`; old readers unaffected):

```json
{
  "provider": "hetzner",
  "checked_at": "2026-12-13T09:00:00Z",
  "server_list_complete": true,
  "known": [],
  "resources": [],
  "warnings": [],

  "servers_listed": true,
  "leftovers_complete": true,
  "pricing_complete": true,
  "currency": "EUR",
  "servers": [{
    "id": "58123401", "name": "daal-fsn1-0011223344556677", "status": "running",
    "server_type": "cx22", "location": "fsn1",
    "public_ip": "203.0.113.7", "public_ipv6": "2a01:4f8:c0c:1::",
    "created": "2026-11-19T10:02:11Z",
    "labels": {"managed-by": "daal-deploy", "daal-relay": "daal-fsn1-0011223344556677"},
    "daal_marked": true,
    "daal_relay": "daal-fsn1-0011223344556677",
    "daal_uses": "",
    "derived_name": true,
    "provable": true,
    "delete_protected": false, "rebuild_protected": false, "backups": false,
    "primary_ipv4_id": "777", "primary_ipv4_auto_delete": true,
    "floating_ip_ids": ["888"], "volume_ids": [],
    "monthly_cents": 519, "price_known": true,
    "price_parts": {"server": 399, "primary_ipv4": 60, "backups": 0, "volumes": 0, "floating_ips": 60},
    "saves_cents": 459,
    "claim": {"by": "relay", "record_index": 0},
    "audit_verdict": "in-use"
  }],
  "leftovers": [{
    "kind": "primary-ip", "id": "999", "name": "primary_ip-999", "location": "nbg1",
    "address": "198.51.100.4", "size_gb": 0, "created": "2026-10-01T00:00:00Z",
    "daal_marked": false, "daal_relay": "",
    "monthly_cents": 60, "price_known": true,
    "audit_verdict": "", "reclaimable": false
  }]
}
```

**Field rules:**
- **Arrays.** `servers` and `leftovers` are never `null`; they are `[]` when empty.
- **`daal_marked`:** both `managed-by=daal-deploy` and `daal-relay` are present. `daal_relay` is the label value only when `daal_marked`, else `""`. `daal_uses` is the `daal-uses` label value, or `""`.
- **`derived_name`:** the name matches the derived shape. Use the existing regexp or helper that `audit.go` uses for `unproven`.
- **`provable`:** `provablyDaal`.
- **`ipv4_kept`:** the server's IPv4 was on the account before the server. Hetzner: its primary IPv4 was created more than 10 minutes before the server, or the primary-IP list did not return it, or the server has a public IPv4 but no primary-IP id. Vultr: its main IP is a reserved IP, or the reserved-IP list could not be read.
- **`claim`:** computed by `claimsFrom` (hetzner/audit.go ~167; vultr/audit.go ~68) over the `--record-file`s, in this order:
  1. `id`: a record's `server_id` equals the server id.
  2. `relay`: the server's effective relay label (`daal_uses` if non-empty, else `daal_relay`) equals a record's derived name.
  3. `address`: a record's `public_ip` or `server_ipv4` equals the server's IPv4, and either that record names no `server_id`, or the server has `ipv4_kept`, or carries a Daal mark (`daal_marked`, `daal_uses`, `derived_name`) that names that record's relay or no relay (§3.2 rule 5). Otherwise the address is a recycled one and is no claim.

  `record_index` is the 0-based position in the `--record-file` order. `null` when there is no claim.
  - Add a `claims.addresses map[string]int` to `claimsFrom` in both adapters.
- **`audit_verdict`:** the verdict of this server's audit resource when the audit lists it, else `""`.
- **`monthly_cents`:** the sum of the known `price_parts`. It is `null` only when the server part is unknown.
- **`price_known`:** false if any part is unknown.
- **`saves_cents`:** what deleting **only this server** stops billing = `server + backups + (primary_ipv4 if primary_ipv4_auto_delete)`. It is `null` when the server part is unknown. Attached volumes and floating IPs keep billing after the delete; they show under the server's Details.
- **Totals are not computed in Go.**

**Hetzner prices** (EUR, gross, cents; one `Pricing.Get` per run, the same call `standby.go:383` makes):
- **server:** `TypeMonthlyGross` from the server object, so retired types still get a price.
- **primary_ipv4:** `Pricing.PrimaryIPs` entry with type `ipv4`, at this location, monthly gross. Only when `PrimaryIPv4ID != ""`.
- **backups:** `server × ServerBackup.Percentage / 100`, when `BackupsOn`. Round half up.
- **volumes:** `size_gb × Volume.PerGBMonthly.Gross` for attached volumes.
- **floating_ips:** for each attached floating IP, `Pricing.FloatingIPs[type].Pricings[home_location]`, the same lookup as `FloatingIPMonthlyPrice`.
- **If `Pricing.Get` fails:** `pricing_complete=false`, a warning, `server` parts are still known (they come from the server object), and the other parts are unknown.

**Hetzner leftovers.** Two extra calls (`PrimaryIP.All`, `Volume.All`); floating IPs come from the audit's existing `FloatingIPList`, which must list ALL floating IPs, not only labelled ones. Verify and widen it if needed.
- **`primary-ip`:** `AssigneeID == 0` and `Type == ipv4`. IPv6 primary IPs are skipped because they are free.
- **`volume`:** `Server == nil`.
- **`floating-ip`:** `Server == nil`, labelled or not. Copy `audit_verdict` and `reclaimable` from the audit resource with the same id.
- If either extra call fails: `leftovers_complete=false` and a warning. Exit 0.

**Hetzner audit with `daal-uses`** (G4 lands this; listed here for the shape): a server whose `daal-uses` is non-empty and ≠ `daal-relay`/name, and which is not claimed by id or by its `daal-uses` relay, gets verdict `unproven` with the reason `"re-used by another relay"`.

**Vultr:**
- **Price:** one `/plans` read is turned into `map[planID]monthly_cost`; refactor `PlanPrice` (~413) to use the shared map. `server` = `round(monthly_cost × 100)`, `currency: "USD"`.
- **Backups:** when backups are on, `backups` is unknown and `price_known=false`.
- **No primary IPs.** `primary_ipv4_id` is `""`.
- **Delete protection:** none; both flags are `false`.
- **Leftovers:**
  - `reserved-ip` with no `instance_id`: price unknown.
  - `block` with an empty `attached_to_instance`, from `GET /blocks` (wire `cost`): `monthly_cents = round(cost × 100)`.
- **Unchanged:** `/instances` pagination (~157-194).

**Exit codes:**
- Exit 1 when the server list itself fails. The error text goes to stderr, unchanged, so `classify_failure` still works.
- Exit 2 for usage errors.
- Exit 0 otherwise.

**API cost:** Hetzner about 7 requests per run; Vultr about 6. hcloud-go retries 429s itself (`client_handler_retry.go`). Vultr does not, so a Vultr 429 surfaces as exit 1 → `failed`.

**Tests (G2):**
- `hetzner/audit_servers_test.go`:
  - fields emitted;
  - `[]` is never `null`;
  - a retired type priced from the server object;
  - primary IPv4 added;
  - backups percentage;
  - volume size × per-GB;
  - attached floating IP in `price_parts` but not in `saves_cents`;
  - `primary_ipv4_auto_delete=false` excluded from `saves_cents`;
  - `Pricing.Get` failure → `pricing_complete=false` with the server part known;
  - leftovers: only unassigned IPv4 primary IPs, only unattached volumes, unlabelled unassigned floating IPs included;
  - `claim` by id, relay (incl. `daal_uses`) and address, with `record_index`;
  - the audit resources are unchanged with and without the flag (golden compare);
  - one `ServerList` call total (fake counts calls).
- `vultr/audit_servers_test.go`:
  - `date_created`;
  - plan map price;
  - backups → unknown;
  - unattached reserved IP price unknown;
  - block `cost`.
- `cli/cli_account_test.go`: golden JSON for `--with-servers`; an adapter without the interface → `servers_listed` absent plus the warning.

### 4.3 Commit G3: `account-delete-server`

**Dispatch.** Add `account-delete-server` to the dispatch in `GO/cli/cli.go` (~139); the implementation goes in `cli_account.go`.

```
daal-deploy account-delete-server --provider hetzner|vultr --token-file F
  [--record-file R]...
  --server-id ID --expect-name N --expect-created RFC3339 [--expect-ipv4 IP]
  [--claim-server-id X]... [--claim-ip X]...
  --yes --json
```

**Usage errors, exit 2:** an empty `--server-id`, `--expect-name` or `--expect-created`; a bad RFC3339; a missing `--yes`.

**Other exits:** Exit 1 only when the token or a file cannot be read. Every refusal is exit 0 with a JSON outcome.

**Interface** (`GO/provider/audit.go`):
```go
type ServerDeletePick struct {
    ID, ExpectName, ExpectIPv4 string
    ExpectCreated time.Time
    ClaimServerIDs, ClaimIPs []string
}
type AccountServerDeleter interface {
    DeleteAccountServer(ctx context.Context, records []OperatorRecord, pick ServerDeletePick) (*ReclaimReport, error)
}
```

**New outcome codes,** beside `ReclaimKept*` (~327): `ReclaimKeptChanged = "kept_changed"` and `ReclaimKeptProtected = "kept_protected"`.

**Steps** (Hetzner `providers/hetzner/delete_server.go`, new; Vultr `providers/vultr/delete_server.go`, new):
1. **Audit.** Run `auditAccount(ctx, records, true)`. If `!ServerListComplete`: outcome `kept_list_unreadable`, delete nothing.
2. **Find the id in the snapshot.**
   - Absent → `already_gone`, `deleted: true`.
   - Status `deleting` → `already_gone`, `deleted: true`.
3. **Fingerprint.** If any of these fails → `kept_changed`:
   - name == `ExpectName`;
   - `Created.Unix() == ExpectCreated.Unix()`;
   - if `ExpectIPv4 != ""`, the public IPv4 == `ExpectIPv4`.
4. **Claims** → `kept_claimed` if any of these holds:
   - the snapshot's `claim != nil`;
   - `audit_verdict == "in-use"`;
   - the id ∈ `ClaimServerIDs`;
   - its IPv4 ∈ `ClaimIPs`;
   - any of its attached floating IP **addresses** ∈ `ClaimIPs`;
   - any of its attached floating IP **ids** is a record's `floating_ip_id`.
5. **Protection.** `DeleteProtected` → `kept_protected`.
6. **Daal-proven path** (`provablyDaal`). Call the existing `reclaimServer(res, …)`. It re-reads, re-checks the labels, deletes, and runs `sweepAfterServerReclaim`: the `daal-relay-<id>` firewall if nothing else is behind it, the one-shot keys if no server of that relay is left, and that relay's unrecorded labelled floating IPs. Pass the audit resource; the verdict is `unclaimed` here, because step 4 refused every claim.
7. **Otherwise (server only):**
   - Re-read with `ServerByID`.
     - Gone → `already_gone`.
     - If the name or created time differs, or it is now `provablyDaal` → `kept_changed`.
   - `ServerDelete(id)`. An error → `delete_failed`.
   - Then `FirewallDeleteForServer(id)`, which keeps a shared firewall; its result is an extra outcome of kind `firewall`.
   - No key or floating IP calls.
8. **Primary IP left.** If `primary_ipv4_id != ""` and `!primary_ipv4_auto_delete`, add the warning `primary_ip_left:<id>`.

**Vultr** follows the same steps:
- Daal-proven → `vultr/reclaim_server.go`'s delete and sweep.
- Otherwise `InstanceDelete`, with no firewall sweep. Vultr firewall groups are per relay and not per instance; they are left for `account_cleanup`.
- No protection step.

**Output:** the existing `provider.ReclaimReport` JSON:
```json
{"outcomes":[{"kind":"server","id":"12345","name":"…","deleted":true,"code":"deleted","reason":"…"},
             {"kind":"firewall","id":"…","deleted":true,"code":"deleted"}],
 "warnings":["primary_ip_left:777"]}
```

**Comment fix.** Correct the stale comment at `GO/provider/audit.go:69` ("It will never delete a server"): name `account-delete-server` and reclaim's `IncludeUnclaimedServers`.

**Tests (G3, both adapters, using fakes):**
- list incomplete → `kept_list_unreadable`, zero delete calls;
- absent → `already_gone`; `deleting` → `already_gone`;
- name, created and IPv4 mismatches → `kept_changed`;
- claim by record id, by relay, by record address, by `--claim-server-id`, by `--claim-ip`, and by a record's floating IP attached → `kept_claimed`;
- `in-use` → `kept_claimed`;
- protected → `kept_protected`;
- provable → one ServerDelete plus the sweep calls;
- unmarked → exactly one ServerDelete plus one FirewallDeleteForServer, with no key or floating-IP calls;
- changed between the snapshot and the re-read → `kept_changed`;
- delete error → `delete_failed`;
- `primary_ip_left` warning;
- CLI: missing `--yes`, empty flags or a bad time → exit 2.

### 4.4 Commit G4: `daal-uses` label and the identity check on deletes (Hetzner)

**Write the label.**
- In `hetzner/provider.go`, `ModeRebuildYours` path (~224, before `ServerRebuild` at ~360): read the server's labels, set `daal-uses=<derivedServerName(pub, region)>` in that map, and call a new client method `ServerSetLabels(ctx, id, labels map[string]string) error` (live: `Server.Update` with the whole merged map).
- **Fail-closed.** On error, return a provision failure before any rebuild. Error text: `"could not mark the server for this relay: …"`.
- `ModeCreate` and `ModeAdopt` are unchanged; their own labels already prove them.
- Add `ServerSetLabels` to the client interface, the live client and the `fakeClient` (`provider_test.go`).

**Audit** (`hetzner/audit.go` `auditServers` ~266):
- Claims match on the effective relay label (`daal-uses` if set).
- A marked server with `daal-uses` set and ≠ name, and no claim → `unproven`, reason `"re-used by another relay"`.
- `provablyDaal` gains the `daal-uses` clause, so reclaim refuses it with `kept_unproven`.

**Identity check on `Decommission`** (`hetzner/provider.go` ~854) **and `Reprovision`** (~778). After `resolveServerID` and before `ServerDelete`:
- read the server;
- if `labels["daal-uses"] != ""` and (the record lacks pubkey/region, or `labels["daal-uses"] != derivedServerName(rec)`): refuse;
- the refusal is a new error, `provider.ErrServerReused`;
- the CLI exits **8** with stderr `server_reused: <id> now runs another relay`.

Verify that exit 8 is unused by `decommission` (0/1/6/7) and `reprovision`; pick the next free code if it is not.

**Vultr:** no change. Vultr cannot reuse a server.

**Tests (G4):**
- rebuild_yours merges `daal-uses` and keeps the other labels;
- a label write failure → provision fails and no `ServerRebuild` call;
- audit gives `unproven` for a mismatched `daal-uses`;
- a claim via `daal-uses` gives `in-use`;
- reclaim refuses (`kept_unproven`);
- Decommission refuses with exit 8 when `daal-uses` differs, and when the record lacks a pubkey while `daal-uses` is set;
- Decommission proceeds when `daal-uses` equals the record's derived name;
- Reprovision gets the same refusal.

---

## 5. Rust (daal-wizard, src-tauri)

### 5.1 Commit R1: bridge (`WZ/cli_bridge.rs`)

**`run_account_audit`** (trait ~775, impl ~2648) gains `with_servers: bool`. On `flag_not_defined(e, "with-servers")` it runs again without the flag; `servers_listed` then deserialises to false.

**New row types** (`#[derive(Deserialize, Serialize, Clone, Debug, Default)]`, every field `#[serde(default)]`, every `Vec` `null_default`):
- `ListedServerRow`: all the server fields in 4.2. Cents are `Option<i64>`. `claim: Option<ServerClaimRow { by: String, record_index: usize }>`. `labels: BTreeMap<String,String>`.
- `ListedLeftoverRow`: all the leftover fields in 4.2.

**`AccountAuditReport`** (~409) gains `servers_listed`, `leftovers_complete`, `pricing_complete`, `currency`, `servers`, `leftovers`.

**Round-trip test.** Add `bridge_round_trip_keeps_every_server_field`: parse the G2 golden JSON, re-serialise, and compare key sets. This answers the silent-drop warning at ~356-366.

**New delete call:** `run_account_delete_server(args: &AccountDeleteServerArgs) -> Result<ReclaimReportRow>` (trait plus impl, `MockRunner` records the args). Args:
- `provider`, `token_file`, `record_files: Vec<PathBuf>`;
- `server_id`, `expect_name`, `expect_created_rfc3339`, `expect_ipv4: Option<String>`;
- `claim_server_ids: Vec<String>`, `claim_ips: Vec<String>`.

On `verb_unknown` it returns `E_DEPLOY_TOO_OLD`.

**`run_decommission` and `run_reprovision`:** exit 8 maps to the new `WizardError::ServerReused { server_id }` (code `E_SERVER_REUSED`).

**`run_list_servers` is unchanged.** It is still used by `publisher_backup::replace_hosting_key` (~2949) and by the old-helper fallback.

**Android:** the engine `.so` must be rebuilt with G1-G4 (see W5). The bridge's fallbacks cover a stale `.so`.

### 5.2 Commit R2: `WZ/servers.rs` (new module), read side

**Generalise `setup_recovery::group_accounts`** (~576) into `servers::gather_accounts(ctx) -> Result<Vec<AccountToken>>`:
- **Tokens:**
  - for each `p` in `hosting_account::PROVIDERS`: `custody_get(hosting_account::account_alias(p))` when present → source `accounts_page`;
  - plus every non-decommissioned row's `cloud_token_keystore_alias` → source `relay`.
- **Grouping:** by `(provider, sha256(token))`.
- **`account_key`:** `"{provider}:acct"` when the group contains the Accounts-page key, else `"{provider}:r{min relay id}"`.
- **`relay_ids`:** all rows in the group; may be empty.
- **Locked custody:** `custody_get` returning `E_CUSTODY_LOCKED` makes the whole call return `Err(E_CUSTODY_LOCKED)`.
- **Replace every `relay_ids[0]` use** (setup_recovery.rs ~617, ~763, ~813) with names built from the sanitised `account_key`: staging `check-{k}` / `reclaim-{k}` / `delete-{k}`.

**`records_for_provider`** (setup_recovery.rs ~619) is reused as is. It returns `(paths, index_to_row_id: Vec<i64>)`; extend it to return the index map if it does not already.

**`local_claims`:** as in §3.1. **`relay_has_extras`:** as in §3.2.

**`classify(report: &AccountAuditReport, claims: &LocalClaims, index_to_row: &[i64], rows: &RowsById, draft_op: Option<i64>, busy: bool) -> Vec<ServerRow>`** is pure. It implements §3.2.

**Types (serde, snake_case):**
```rust
pub struct ServersOverview {
    pub accounts: Vec<ServersAccount>,
    pub checked_at_unix: i64,
    pub not_here_sig: String,          // sha256 hex of sorted "{provider}:{id}" of not_here servers; "" if any account incomplete/errored/old
}
pub struct ServersAccount {
    pub account_key: String,
    pub provider: String,
    pub source: String,                // "accounts_page" | "relay"
    pub relay_ids: Vec<i64>,
    pub error_code: String,            // "" | "offline" | "token_rejected" | "cannot_list" | "deploy_too_old" | "failed"
    pub error_detail: String,          // raw-ish reason for Details only
    pub complete: bool,                // server_list_complete && error_code=="" 
    pub servers_listed: bool,          // false => old helper fallback
    pub leftovers_complete: bool,
    pub pricing_complete: bool,
    pub currency: String,              // "EUR" | "USD"
    pub busy: bool,
    pub servers: Vec<ServerRow>,
    pub leftovers: Vec<LeftoverRow>,
    pub free_leftovers: Vec<AccountItem>,   // existing account_items output: ssh keys + firewalls, can_delete per existing rules
    pub totals: Totals,
    pub details: Vec<String>,          // warnings, "merged two keys", "intersecting not identical", one-project note
}
pub struct ServerRow {
    pub id: String, pub name: String, pub status: String,
    pub server_type: String, pub location: String,
    pub public_ip: String, pub public_ipv6: String,
    pub created_unix: i64,
    pub place: String,                 // this_setup|here|here_setup|here_spare|spare|deleting|daal_elsewhere|not_daal|unknown
    pub relay_id: Option<i64>,
    pub relay_name: String,            // row nickname or "" (UI applies relayTitle fallback)
    pub match_by: String,              // ""|"id"|"journal"|"address"|"relay"
    pub monthly_cents: Option<i64>,
    pub saves_cents: Option<i64>,
    pub price_known: bool,
    pub price_parts: PriceParts,       // Option<i64> each
    pub delete_protected: bool,
    pub can_delete: bool,
    pub can_pick: bool,
    pub fresh_blocked: String,         // ""|"address"|"extras"|"status" (only for place=="here")
    pub floating_ip_ids: Vec<String>,
    pub volume_ids: Vec<String>,
    pub primary_ip_left_risk: bool,    // primary_ipv4_id != "" && !auto_delete
}
pub struct LeftoverRow {
    pub kind: String, pub id: String, pub name: String, pub location: String,
    pub address: String, pub size_gb: i64, pub created_unix: i64,
    pub place: String,                 // here|daal_elsewhere|not_daal
    pub addon: bool,                   // a standby add-on address (mark_addon_items) — never a leftover cost line, shown with its relay
    pub monthly_cents: Option<i64>, pub price_known: bool,
    pub can_delete: bool,              // true only for a Daal-proven orphan floating IP that account_items marks deletable
    pub item_kind: String,             // AccountItem.kind to pass to account_cleanup when can_delete
}
pub struct Totals {                    // per account; the UI sums per currency across accounts
    pub currency: String,
    pub all_cents: i64, pub all_unknown: u32,
    pub not_here_cents: i64, pub not_here_count: u32, pub not_here_unknown: u32,
}
```

**`servers_overview(ctx) -> Result<ServersOverview>`** (Tauri `wizard_servers_overview`), read-only, no locks taken. For each account:
- **Unsupported provider** (`digitalocean`, `linode`, anything without a list adapter): `error_code="cannot_list"`, no CLI call.
- **Audit:** stage records, then `run_account_audit(with_servers=true)`. `classify_failure` maps the error to `offline` / `token_rejected` / `failed`.
- **Old helper** (`servers_listed == false`): also call `run_list_servers`. Classify with rules 0-5 only; everything else gets `unknown`. No prices, no deletes. Put `deploy_too_old` in `details`, not in `error_code`; the UI shows `pub.servers.too_old`.
- **Free leftovers and orphan floating IPs:** run the existing `account_items` and `mark_addon_items` on the same report. Keys and firewalls go to `free_leftovers`. Floating-IP items merge into the matching `LeftoverRow` (by id) to set `can_delete` / `item_kind` / `addon`. **Server items from `account_items` are dropped:** servers come only from `servers`.
- **Busy:** `journal_locked` or any `relay_lock::held_by_other(db, row)` on this provider → `busy = true`, every `can_delete = false`, detail `"a change is running"`.
- **Merge:** after all accounts are read, merge accounts of one provider whose server-id sets intersect, or whose floating-IP id sets intersect when both have no servers.
  - Keep the `accounts_page` account's key, else the lowest.
  - Union the `relay_ids`.
  - Keep one copy of each server and leftover (dedupe by id).
  - Add a detail `"two keys open this account"`.
- **Totals:** per account. `all_*` over servers + leftovers (excluding `addon` leftovers, which are already in a relay's cost; they still show). `not_here_*` over servers whose place is in `not_here` (§3.2).
  - `monthly_cents = None` counts in `*_unknown`.
  - Totals are only meaningful when `complete`; the UI hides them otherwise.
- **`not_here_sig`:**
  - Computed only if every account is `complete && servers_listed && error_code==""`; otherwise `""`.
  - Then write the reminder cache (§5.6) in the same call.

**`list_existing_servers(ctx, operator_id) -> Result<ExistingServers>`** (rewritten; Tauri name unchanged `wizard_list_existing_servers`):
```rust
pub struct ExistingServers { pub reuse_supported: bool, pub complete: bool, pub servers: Vec<ServerRow> }
```
- It uses only this draft's token (one account), and calls `classify(..., Some(operator_id), busy)`.
- `reuse_supported = provider == "hetzner"`.
- Every server is returned; the sort order is in the UI.
- Errors propagate. No `[]` on error.
- The PB-26 filter at ~1062-1087 is deleted.

### 5.3 Commit R2 (continued): guard in `provision_run`

`provision_run(ctx, operator_id, existing_server_id, take_over_from: Option<i64>)` (WZ/commands.rs ~3525; Tauri `wizard_provision_run` gains an optional `takeOverFrom: number | null`). After the existing journal checks and before staging:
- If `existing_server_id != ""`, build `local_claims(provider, Some(operator_id))`. If `by_record_id`, `by_journal_id` or (through a fresh `run_list_servers` lookup of that id's IPv4) `by_ip_unnamed` names a row R, or `by_ip` does and the server's name is that record's derived name (or the record has none) or its IPv4 is an address this phone keeps (kept or unreleased; `list-servers` gives no labels and no `ipv4_kept`; §3.2 rule 5). This guard is weaker than the page: a hand-named server with only a `daal-uses` label, or on a kept primary IPv4 this phone does not track, passes it; the page shows such a server as `here` with `fresh_blocked = "address"`, so the wizard never offers it for a build:
  - if `take_over_from == Some(R)`, run the take-over (§5.4);
  - otherwise return `E_SERVER_IN_USE_HERE`, with no CLI call.
- If `take_over_from` is `Some` but no claim names it → `E_STALE`.

### 5.4 Commit R3: take-over inside `provision_run` (Start fresh)

Steps, in order. Each failure returns before anything changes.
1. `let _g = relay_lock::try_hold(db, X)` → `E_BUSY` if held.
2. X's journal `is_locked` → `E_SETUP_RUNNING`.
3. Re-read row X:
   - status must be `provisioned`, and its record `server_id` must equal S → otherwise `E_STALE`;
   - X's `cloud_provider` must equal the draft's → otherwise `E_STALE`.
4. `relay_has_extras(ctx, X)` → `E_HAS_EXTRAS`.
5. **Write the draft's claim first.**
   - `provision_journal::prepare(draft)`, then append one line: `{"v":1,"ev":"begin","seq":0,"ts":<now>,"provider":p,"region":<draft region>,"relay_name":"","existing_server_id":S,"mode":"rebuild_yours","by":"app"}`.
   - Add a journal helper `provision_journal::append_claim(dir, op, provider, region, server_id, ts)`.
   - The helper's own later `begin` replaces it as `last_begin`. Verify that the helper appends and does not truncate; if it truncates, its own begin names S too.
   - From now on S is `this_setup` for the draft and `here_setup` for everything else, so it is never deletable.
6. Same as "Remove from Daal only", but without the second lock: `left_by_local_removal` plus `cancel_and_cleanup(X)` (commands.rs ~3293-3306).
   - Factor that pair into `fn forget_relay_locally(ctx, X)` and call it from both places.
   - Then `servers::forget_check(db)`.
7. Drop X's lock and continue with the normal provision. Go picks `ModeRebuildYours` (no server under the draft's derived name), writes `daal-uses` (G4), and is never rolled back.

**On failure after step 6:** S stays claimed by the draft journal; the wizard resumes through `existingAfterFailure` / `performRecovery` as today. X's people have already lost the connection; the confirm sheet said so.

### 5.5 Commit R3: `server_delete` and `discard_empty_draft`

**`server_delete(ctx, account_key, server_id, expect_name, expect_created_unix, expect_ipv4) -> Result<ServerDeleteReport>`** (Tauri `wizard_server_delete { accountKey, serverId, expectName, expectCreatedUnix, expectIpv4 }`, registered in TA beside `wizard_account_cleanup` ~1777 and in the handler list ~4875):
1. `static DELETE_GATE: Mutex<()>` `try_lock` → `E_BUSY`.
2. `gather_accounts`; no account has `account_key` → `E_STALE`. A provider outside hetzner/vultr → `E_UNSUPPORTED`.
3. Any row on this provider with a locked journal → `E_SETUP_RUNNING`. Any `relay_lock::held_by_other` → `E_BUSY`.
4. Fresh `local_claims(provider, None)`: the id ∈ `by_record_id` ∪ `by_journal_id`, or `expect_ipv4` ∈ `by_ip_unnamed`, or `expect_ipv4` ∈ `by_ip` and `expect_name` is that record's derived name (or the record has none) → `E_ON_THIS_PHONE`. The derived shape is the provider's: Vultr's has exactly three dash-separated parts. No CLI call.
5. Stage `records_for_provider`. Pass:
   - `--claim-server-id` for every id in `by_journal_id` and `by_record_id`;
   - `--claim-ip` for every key of `by_ip` plus every journal server `public_ip`, except `expect_ipv4` (a record or journal that names another server: the helper judges a record's address from the records, with the server's marks, §3.2 rule 5; a journal's address it never sees, and it is dropped as the page drops it, since `classify` reads journals by id only), plus the kept and unreleased addresses (always).

   Run `run_account_delete_server`.
6. Map the outcomes to:
   ```rust
   pub struct ServerDeleteReport {
       pub code: String,               // deleted|already_gone|kept_changed|kept_claimed|kept_protected|kept_list_unreadable|delete_failed
       pub swept: Vec<CleanupOutcomeRow>,   // non-server outcomes, for Details
       pub primary_ip_left: Option<String>,
       pub warnings: Vec<String>,
   }
   ```
7. On `deleted` / `already_gone`: `servers::forget_check(db)`.

**`account_cleanup`** (setup_recovery.rs ~787) now rejects any item with `kind == "server"` with `E_INVALID` before any CLI call. Its other behaviour is unchanged; it also reads tokens through `gather_accounts`.

**`discard_empty_draft(ctx, operator_id) -> Result<bool>`** (Tauri `wizard_discard_empty_draft`):
- The row must be `pre-provision`.
- If there is no journal, or the journal summary has `servers.is_empty() && other_live.is_empty() && !unanswered_server_intent`: `cancel_and_cleanup(op)` and return `true`.
- Otherwise return `false` (the draft stays resumable).

### 5.6 Commit R4: reminder cache (`V023`)

**Migration** `client-shell/tauri/daal-wizard/migrations/V023__servers_check.sql`:
```sql
CREATE TABLE servers_check (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  checked_at INTEGER NOT NULL,
  summary_json TEXT NOT NULL,
  seen_sig TEXT NOT NULL DEFAULT ''
);
```
The panic wipe removes `wizard.db` (`daal-desktop-core/src/wipe.rs:402`), so nothing extra is needed there.

**`summary_json`:**
```json
{"ok":true,"sig":"…","count":2,"totals":[{"currency":"EUR","cents":918}],"unknown":0}
```
- `ok=false` when any account is incomplete, errored, `!servers_listed`, or there are no accounts.

**Functions in `servers.rs`:**
- `write_check(db, &ServersOverview, now)`: called from `servers_overview`.
- `forget_check(db)`: `DELETE FROM servers_check`. Call it from:
  - `backup_restore` (after the commit) and `finish_pending_restore` (publisher_backup.rs ~2602, ~2782);
  - `hosting_account::connect` / `disconnect`;
  - `relay_destroy_with` on success;
  - `provision_run` on success and in take-over step 6;
  - `server_delete` (deleted / already_gone).
- **`servers_reminder(ctx, force: bool) -> Result<ServersReminder>`** (Tauri `wizard_servers_reminder`):
  ```rust
  pub struct ServersReminder { pub show: bool, pub count: u32, pub totals: Vec<CurrencyCents>, pub unknown: u32, pub sig: String, pub checked_at_unix: i64 }
  ```
  1. If `!force`, a row exists and `now - checked_at < 86_400`: answer from the cache.
  2. Otherwise:
     - if no token exists → `show:false` (no call);
     - if custody is locked → keep the cache, answer from it, no prompt;
     - if any journal is locked or any relay lock is held → keep the cache;
     - else run `servers_overview` (which writes the cache).
  3. `show = ok && count > 0 && sig != seen_sig`.
- **`servers_reminder_seen(ctx, sig)`** (Tauri `wizard_servers_reminder_seen`): sets `seen_sig = sig`. The UI calls it after the Servers page renders a complete overview, with `overview.not_here_sig` when non-empty.

**Time** comes from `ctx.clock`, so tests can control it.

**Tests (R1-R4):**
- **Bridge:**
  - new fields parse;
  - old JSON gives `servers_listed=false`;
  - `with-servers` unknown → second call without the flag;
  - the round-trip key-set test;
  - delete args rendering;
  - `verb_unknown` → `E_DEPLOY_TOO_OLD`;
  - exit 8 → `E_SERVER_REUSED`.
- **`classify` table** (one test per §3.2 row):
  - draft journal;
  - pre-provision record id;
  - provisioned record id;
  - pre-provision journal id;
  - provisioned journal-only id → `here_spare`;
  - `server_ipv4` match;
  - relay claim with an empty record id → `here_setup`;
  - relay claim with another record id → `spare`;
  - deleting;
  - marked / `daal_uses` / derived-name → `daal_elsewhere`;
  - bare → `not_daal`;
  - decommissioned rows ignored;
  - incomplete → nothing deletable;
  - busy → nothing deletable;
  - protected;
  - vultr `can_pick=false`;
  - `fresh_blocked` for address / extras / status.
- **gather:**
  - an Accounts-page key with no relay (no panic, key `hetzner:acct`);
  - the same key as a relay → one account;
  - intersecting ids merged, with the Accounts key kept;
  - digitalocean → `cannot_list` with no CLI call;
  - custody locked → `Err`.
- **Totals:** per currency; unknown counts; addon leftovers excluded; `not_here_sig` empty when any account is incomplete.
- **`server_delete`:**
  - stale key → `E_STALE`;
  - claimed id, journal id or IP → `E_ON_THIS_PHONE` with no CLI call (the mock asserts zero calls);
  - journal locked → `E_SETUP_RUNNING`;
  - relay lock held in another thread → `E_BUSY`;
  - second concurrent call → `E_BUSY`;
  - the `--claim-*` args are passed;
  - too old → `E_DEPLOY_TOO_OLD`;
  - forget_check runs on deleted.
- **`account_cleanup`** rejects the `server` kind.
- **PB-26 rewrite:** `publisher_alone_tests.rs:1377` becomes `a_new_relay_sees_every_server_with_its_place`. The other relay's server → `here` with that relay's id; the address-only match → `match_by=address`, `fresh_blocked=address`; server 555 → `not_daal`.
- **Provision guard:**
  - `provision_run_refuses_a_server_another_relay_here_uses` (no CLI call);
  - `take_over_refuses_when_locked` (`E_BUSY`);
  - `…_journal_locked` (`E_SETUP_RUNNING`);
  - `…_stale` (`E_STALE`);
  - `…_extras` (`E_HAS_EXTRAS`);
  - `take_over_writes_the_draft_claim_before_forgetting_x`: kill between steps 5 and 6 with a mock that fails `cancel_and_cleanup`, and assert that S classifies as `here_setup` and is never deletable;
  - `take_over_forgets_x_and_provisions_with_existing_id`.
- **`discard_empty_draft`:** an empty journal → true and the row is gone; a live server in the journal → false and the row is kept.
- **Reminder:**
  - the 24 h cache;
  - `force`;
  - `seen_sig`;
  - custody locked → cache answer, no prompt;
  - incomplete → `show:false`;
  - forget on restore, delete and take-over;
  - a V023 migration test (fresh and upgrade).
- **`relay_destroy_with` / rotate on `E_SERVER_REUSED`:** see 5.7.

### 5.7 Commit R4: handling `E_SERVER_REUSED` on the old paths

- **`relay_destroy_with(.., delete_server=true)`:** when decommission returns `ServerReused`, finish as "Remove from Daal only" (`forget_relay_locally`). The report gets `server_kept_reason: "reused"`, and the server is listed as kept, not deleted, not billing for this relay.
  - UI: `RelayDestroySheet` shows `pub.relays.destroy.server_reused`.
- **Rotation** (`rotate_execute_inner`, reprovision step): `ServerReused` returns `E_SERVER_REUSED` **before** any delete. The relay status is unchanged (not `rebuild_failed`). UI `failureText.ts` maps it to `pub.fail.server_reused`.
- **Tests:**
  - `destroy_with_server_reused_forgets_locally_and_reports_kept`;
  - `rotate_with_server_reused_changes_nothing`.

---

## 6. UI (client-ui)

### 6.1 Commit U1: types, bindings, pure logic

**`UI/publisher/wizardCommands.ts`:**
- **Types:** `ServerRow`, `LeftoverRow`, `ServersAccount`, `ServersOverview`, `ExistingServers`, `ServerDeleteReport`, `ServersReminder`, mirroring §5.2-5.6 exactly. Cents are `number | null`.
- **Remove:** the old `ExistingServer` (~892); update its users.
- **Bindings:**
  - `serversOverview()` → `wizard_servers_overview`;
  - `listExistingServers(operator_id): Promise<ExistingServers>` (~1697);
  - `serverDelete(accountKey, serverId, expectName, expectCreatedUnix, expectIpv4)`;
  - `discardEmptyDraft(operatorId): Promise<boolean>`;
  - `serversReminder(force)`;
  - `serversReminderSeen(sig)`;
  - `provisionRun(opId, existingId, takeOverFrom?: number | null)`.
- **Removed:** `accountCheck()` (~2194) and the `AccountItem`-only UI types once AccountCheckSheet is gone. Keep `accountCleanup` (~2196).
- **New error codes** go into the existing error-code union and `failureText.ts`:
  - `E_SERVER_IN_USE_HERE`, `E_ON_THIS_PHONE`, `E_HAS_EXTRAS`, `E_STALE`, `E_BUSY`, `E_SERVER_REUSED`, `E_UNSUPPORTED`;
  - plus the existing `E_SETUP_RUNNING`, `E_DEPLOY_TOO_OLD` and `E_CUSTODY_LOCKED`.

**New `UI/publisher/serversView.ts`** (pure):
- `placeKey(row): string`: the place → string key from §7, for `useDeviceT`.
- `sortServers(rows)`: `here`, `here_setup`, `here_spare`, `this_setup` first (by relay name), then the rest by `created_unix`, newest first.
- `totalsByCurrency(accounts, which: 'all' | 'not_here') → {currency, cents, atLeast}[]`: only complete accounts. `atLeast` is true when any unknown price was counted.
- `canDeleteRow(account, row)`: `account.complete && account.servers_listed && !account.busy && row.can_delete`. It double-checks the backend flags; the UI never computes `can_delete` on its own beyond this AND.
- `reminderText(t, r: ServersReminder)`: the count line plus, when `r.unknown === 0`, `sep()` + the money.
- `confirmLines(t, row)`: `[placeWarning, costLine]` (§6.3).

**Tests:** `serversView.test.ts`.

### 6.2 Commit U2: the Servers page

**Routing** (`UI/d2pages/PublisherPage.tsx`):
- `View` (~38) adds `{k:'servers'; from:'accounts'|'list'|number}`.
- Back goes to the `from` view: the accounts page, the relay list, or the relay page.
- `{k:'relay'}` gains the optional `rebuild?: 'same'` (§6.4).

**Component** `UI/publisher/ServersPage.tsx` (new):
- Props: `{ onBack, backLabel, onOpenRelay(id), onConnect(provider), api?: ServersApi }`.
- `ServersApi = { overview, deleteServer, cleanup, seen }`, with a default built from `Wizard.*` (the `ReportsInbox` `InboxApi` pattern).
- Layout: `PageHeader` with title `pub.servers.title`.

**6.2.1 States** (one line each):

| state | condition | shows |
|---|---|---|
| loading | first load | `pub.servers.loading` |
| locked | `E_CUSTODY_LOCKED` | the existing `CustodyGate`, retry on unlock |
| no_key | `accounts.length === 0` | `pub.servers.no_key` + button `common.connect`-style existing key → `onConnect('hetzner')` (opens HetznerSheet via AccountsPage) |
| load_failed | the call threw something else | `pub.servers.err` with `{provider}` = "the hosting company" fallback → use existing `pub.account.load_failed` + `common.try_again` |
| per account `error_code` ∈ offline/token_rejected/failed | | `pub.servers.err` ({provider}) + Try again; reason (`error_detail`) in Details |
| per account `cannot_list` | | `pub.servers.cannot_list` |
| per account `!servers_listed` | old helper | `pub.servers.too_old` above the rows; no prices, no Delete, no total |
| per account `!complete` (no error) | | `pub.servers.partial`; rows shown; no Delete; no total |
| per account `busy` | | `pub.servers.result.busy` line; no Delete |
| complete, nothing | | `pub.servers.empty` |

**6.2.2 Top.** Only when at least one account is complete and listed: one line per currency, `pub.servers.total` or `pub.servers.total_partial` (`{money}` via `money(t, cents, currency)`, addonErrors.ts ~125), joined with `sep()`.

**6.2.3 Account blocks.** A provider heading (`providerLabel`) shows only when there is more than one account. Then the server rows, sorted (`sortServers`):
- **Title:** `relay_name` (through `relayTitle`) for `here*`, otherwise the server name, inside `<bdi dir="ltr">`.
- **Line 1:** the place label (`useDeviceT(placeKey(row))`, `{relay}` = relay title).
- **Line 2:** `pub.servers.since` (`{location}`, `{date}` = `formatDate(locale, created_unix*1000, 'day')`) + `sep()` + `pub.servers.total` with `monthly_cents`, or `pub.servers.price_unknown`.
- **Trailing control:**
  - `here` / `here_setup` / `here_spare` → a chevron that opens the relay (`onOpenRelay`), `dataButton="servers-open-<id>"`;
  - `can_delete` (via `canDeleteRow`) → a ghost danger button `pub.servers.delete`, `dataButton="server-delete"`, `data-server=<id>`;
  - `delete_protected` → the text `pub.servers.protected`;
  - `deleting` → the place line only.
- **Details** (one closed `Disclosure`, existing "Details" key, `dataButton="servers-details"`). Rendered from data, not keys:
  - id, type, IPv4 and IPv6, labels;
  - price parts;
  - attached floating IPs and volumes;
  - `match_by`;
  - account warnings and details;
  - the fold strings `pub.servers.not_counted` and `pub.servers.one_project` (Hetzner only).

**6.2.4 Leftovers** (heading `pub.servers.leftovers`, only if there are any):
- **Row:** kind label (`pub.account.kind.floating_ip` for floating-ip / primary-ip / reserved-ip, new `pub.account.kind.volume` for volume / block), the address or name (LTR), location, price or unknown.
- **`addon` leftovers** are shown with their relay's place line, and get no action.
- **`can_delete`** (Daal-proven orphan floating IP): a Delete button, which opens the confirm and then `api.cleanup(account_key, [{kind:item_kind, id}])` through the existing `account_cleanup`.
- **Others:** the Details fold `pub.servers.leftover.console` ({provider}).

**6.2.5 Free leftovers.** When `free_leftovers` has deletable items, one row: `pub.account.group.free_leftovers` with a count, and a button `pub.servers.clean`. Tapping it opens `useConfirm` (title `pub.setup.recover.confirm.title`, body = the count line, button `pub.account.delete_confirm`, `danger`), then `api.cleanup`. Nothing is pre-ticked; all deletable free leftovers go together.

**6.2.6 Server delete flow:**
1. Tap Delete, then `confirm.ask({ title: t('pub.servers.delete.title',{name}), body: confirmLines(row).join('\n'), confirmLabel: t('pub.servers.delete.go'), cancelLabel: t('common.cancel'), danger: true })`.
2. While running: every Delete on the page is disabled, and the row shows `pub.account.deleting` (existing).
3. Call `api.deleteServer(account_key, id, name, created_unix, public_ip || null)`.
4. **Result:** one line above the list (`data-testid="servers-result"`), mapped by code:

| code / error | line |
|---|---|
| `deleted` | `pub.servers.result.deleted`, plus `pub.servers.result.ip_left` if `primary_ip_left` |
| `already_gone` | `pub.servers.result.gone` |
| `kept_changed`, `E_STALE` | `pub.servers.result.changed` |
| `kept_claimed`, `E_ON_THIS_PHONE` | `pub.servers.result.claimed` (device twin) |
| `kept_protected` | `pub.servers.result.protected` |
| `E_BUSY`, `E_SETUP_RUNNING` | `pub.servers.result.busy` |
| `E_DEPLOY_TOO_OLD` | `pub.fail.deploy_too_old` (existing) |
| `kept_list_unreadable`, `delete_failed`, other | `pub.servers.result.failed` |

   The swept items go in the Details of the result line, reusing the `pub.account.out.*` strings.
5. Then reload `overview()` in every case.

**6.2.7 After a complete load,** call `api.seen(overview.not_here_sig)` when the sig is non-empty.

**Entry points:**
- **AccountsPage** (`UI/publisher/AccountsPage.tsx`, hosting group ~150): a `ListRow` after the Hetzner row. Title `pub.servers.title`, `dataButton="account-servers"`; the subtitle is the reminder cache total (`serversReminder(false)` → `pub.servers.total`) or none. It calls a new prop `onServers()`, and PublisherPage sets `{k:'servers', from:'accounts'}`. The row shows when any hosting key exists (`useAccounts().hetzner`, or any relay has a token).
- **RelayListPage** ⋯ menu: the item `check-account` is renamed to the item id `servers` (label `pub.servers.title`) and opens the View. The condition `anyToken` (~1034) becomes `anyToken || accounts.hetzner`.
- **The reminder line** (6.5).
- **`OtherServerNote.tsx:57`:** it opens the Servers View instead of AccountCheckSheet.

**Removed:**
- `UI/publisher/AccountCheckSheet.tsx`;
- `accountCheck.ts`'s `defaultSelection` and the `deletable` server path. Keep `accountFixture` only if the harness still needs it; otherwise remove the file.
- Rust `account_check` and the Tauri `wizard_account_check` are removed in the same commit.

Update `publisherAlone.test.tsx:509-515` to assert that `listSource` contains `accounts.hetzner` and `k: 'servers'`.

### 6.3 Confirm lines (server delete)

`confirmLines(row)`:
- **Line 1, by place:**
  - `daal_elsewhere` / `spare` → `pub.servers.warn.elsewhere`;
  - `not_daal` → `pub.servers.warn.not_daal`.
- **Line 2:**
  - `saves_cents != null` → `pub.servers.delete.cost` ({money} = saves);
  - else → `pub.servers.delete.final`.

The title names the server: `pub.servers.delete.title` with `{name}` = the server name inside `isolate()`.

### 6.4 Commit U3: New relay wizard (`UI/publisher/PublisherWizard.tsx`)

**Loading** (plan step ~1060-1120):
- **Live:** `Wizard.listExistingServers(opId)` with **no** `.catch(() => [])`. On error: `existingError=true`. The section shows `wiz.plan.existing.failed` and a `common.try_again` button (`dataButton="existing-retry"`); new sizes stay usable.
- **Harness (not live):** also call it when the fake answers it (wrap in try; on `E_NOT_BUILT` keep `[]`).
- **`reuse_supported === false`** (Vultr): hide the section completely.

**Rows.** Every server (`sortServers`) is shown as a button, built from the existing row markup (~1761-1836):
- name (LTR), the place line, then `server_type · location ·` price;
- rows with `can_pick=false` are dimmed and have `aria-disabled`; a tap does nothing;
- remove the always-visible `wiz.plan.existing.note`; delete the key.

**Tap a pickable row** (`useExisting` is never set directly):

| place | action |
|---|---|
| `this_setup` | set `useExisting` (silent, today's behaviour) |
| `here` | open `ServerPickSheet` |
| `daal_elsewhere`, `spare`, `unknown` | `confirm.ask({title: wiz.pick.title, body: [pub.servers.warn.elsewhere, wiz.pick.wipe], confirmLabel: wiz.pick.use, danger: true})` → set `useExisting` |
| `not_daal` | `confirm.ask({title: wiz.pick.title, body: pub.servers.warn.not_daal, confirmLabel: wiz.pick.use, danger: true})` → set `useExisting` |

**`ServerPickSheet`** (new, `UI/publisher/ServerPickSheet.tsx`; radio pattern from `DestroyOption`, `RelayListPage.tsx:320`, which is exported for this):
- Title `wiz.pick.here.title` ({relay}). Line `wiz.pick.here.body`.
- **Radio 1:** `wiz.pick.rebuild` ({relay}), sub `wiz.pick.rebuild.sub`, `dataButton="pick-rebuild"`.
- **Radio 2:** `wiz.pick.fresh`, sub `wiz.pick.fresh.sub`, heavy (red), `dataButton="pick-fresh"`. Only when `fresh_blocked === ""`. Otherwise, one line in its place:
  - `extras` → `wiz.pick.fresh.extras`;
  - `address` / `status` → `wiz.pick.fresh.unsure`.
- **Nothing is selected by default.** The confirm button (`dataButton="pick-confirm"`) is disabled until a choice is made. It is labelled with the choice, and `danger` only for Start fresh.
- **Cancel:** `common.cancel`.

**Rebuild chosen:**
1. `const gone = await Wizard.discardEmptyDraft(opId)`.
2. Then the new prop `onRebuildRelay(relayId)`.
3. PublisherPage sets `{k:'relay', operatorId: relayId, rebuild: 'same'}`.

If the draft was not discarded, it stays in the list as unfinished (no extra text).

**Start fresh chosen:**
- Set `takeOver = {relayId, serverId}` and `useExisting = serverId`.
- The footnote changes to `wiz.plan.existing.fresh.line` ({relay}).
- At Build, `runBuild` (~1130) calls `Wizard.provisionRun(opId, serverId, takeOver.relayId)`.
- **Errors:**
  - `E_HAS_EXTRAS` → `wiz.pick.fresh.extras`;
  - `E_STALE` → reload the list + `pub.servers.result.changed`;
  - `E_BUSY` / `E_SETUP_RUNNING` → `pub.servers.result.busy`;
  - `E_SERVER_IN_USE_HERE` → `pub.fail.server_in_use`.
- `takeOver` lives in React state only, like `useExisting`. After a kill, resume finds S as `this_setup` through the draft journal.

**Build without takeOver.** `provisionRun(opId, existingId, null)`. `E_SERVER_IN_USE_HERE` → `pub.fail.server_in_use`, then reload the list.

**New prop:** `onRebuildRelay?: (relayId: number) => void`, wired in PublisherPage.

### 6.5 Commit U3: same-place rebuild (`RelayRebuild.tsx`, `PublisherRecipientsPage.tsx`)

- **`RebuildLevel`** (~110) becomes `'L2' | 'L4' | 'L5' | 'L6'`. Add a choice card "Same place" (`pub.danger.rebuild.same.title`, action `pub.danger.rebuild.same.action`, sub `pub.danger.rebuild.same.sub`) **first** in the list.
- **The call:** `rotateExecute(op, 'L2', reason, {})`, the same shape as the L4 call (~551) with no region, provider or profile change. Add `L2: '…'` to `DEFAULT_REASON` (~210), English only (an internal reason, not shown).
- **Typed-name step and renew sheet:** unchanged.
- **New prop:** `startMode?: RebuildLevel`. When it is set, the sheet opens straight on that choice.
- **`PublisherRecipientsPage`:** when the view has `rebuild:'same'`, open the Danger zone `Disclosure` and mount `RelayRebuild` with `startMode="L2"` (~2030). Clear the flag when it closes.
- **Backend:** confirm that `rotate_execute_inner` accepts L2 with an unchanged region and profile (guards ~5555-5620). If L2 needs `region` passed explicitly, pass the relay's current region.

### 6.6 Commit U4: the reminder (`RelayListPage.tsx`)

- **When:** on mount and on `visibilitychange` (the existing PublisherPage hook ~133-141 pattern), call `Wizard.serversReminder(false)`. The backend applies the 24 h rule.
- **Errors:** ignored; nothing is shown.
- **Show** when `r.show`: a second `ListRow` in the accounts card (~1063-1082), `dataButton="servers-reminder"`, text `reminderText(t, r)` (device twins). A tap opens `{k:'servers', from:'list'}`.
- **Desktop:** the same component serves desktop. `useDeviceT` picks the `_desktop` keys.
- **Once seen** (the Servers page called `seen`): the next `serversReminder(false)` returns `show:false` from the cache, until the set changes or 24 h pass and a new check finds a different set.

### 6.7 Strings in components

- Technical text (names, ids, IPs, provider text) goes in `dir="ltr"` or `<bdi dir="ltr">`.
- `textAlign:'start'` and logical properties.
- Persian digits come through `money()` / `formatDate()`.

---

## 7. Strings

**Tool.** Every key goes in through `build/finish/calm-text/setstr.py`:
- `"file":"d2-extra"` for `pub.*` (canonical `CS/d2-extra.en.json` / `.fa.json`, mirrored by `tools/sync-i18n.mjs`);
- `"file":"en"` for `wiz.*` (legacy `UI/i18n/en.json` / `fa.json`).

**Persian.** The build put the English text verbatim in as each key's `fa` value, listed NEEDS-FABLE in `docs/fable-farsi-review.md`. The Persian is now written and reviewed on Opus (2026-12-14): the `fa` column below holds the shipped values, `docs/fable-farsi-review.md` no longer lists these keys, and `serversView.test.ts` checks that every key of this feature is Persian with its placeholders kept.

**Screen-text check.** Run `tools/check-screen-text.mjs`. Fold-only keys (marked F) are registered with `--add-fold`. Visible keys are ≤12 words.

| key | file | English | fa |
|---|---|---|---|
| `wiz.plan.existing.note` | en | **DELETE** (and in fa) | — |
| `wiz.plan.existing.failed` | en | Could not read your servers. | سرورهایتان خوانده نشد. |
| `wiz.plan.existing.fresh.line` | en | {relay} is removed. Everyone on it loses the connection. | {relay} حذف می‌شود. اتصال همهٔ افرادش قطع می‌شود. |
| `wiz.pick.here.title` | en | Use {relay}'s server? | از سرور {relay} استفاده شود؟ |
| `wiz.pick.here.body` | en | {relay} stops. Everyone on it loses the connection. | {relay} از کار می‌افتد. اتصال همهٔ افرادش قطع می‌شود. |
| `wiz.pick.rebuild` | en | Rebuild {relay} | ساخت دوبارهٔ {relay} |
| `wiz.pick.rebuild.sub` | en | Keeps its people. They get new files. | افرادش می‌مانند. همه فایل تازه لازم دارند. |
| `wiz.pick.fresh` | en | Start fresh | شروع از اول |
| `wiz.pick.fresh.sub` | en | {relay} and its people are removed. | {relay} و همهٔ افرادش حذف می‌شوند. |
| `wiz.pick.fresh.extras` | en | {relay} has extra addresses. Remove them first. | {relay} آدرس‌های دیگری هم دارد. اول حذفشان کنید. |
| `wiz.pick.fresh.unsure` | en | Open {relay} to check this server first. | برای بررسی این سرور، اول {relay} را باز کنید. |
| `wiz.pick.title` | en | Use this server? | از این سرور استفاده شود؟ |
| `wiz.pick.wipe` | en | Everything on it is deleted. | هرچه رویش هست پاک می‌شود. |
| `wiz.pick.use` | en | Use it | استفاده از سرور |
| `pub.servers.title` | d2-extra | Servers | سرورها |
| `pub.servers.total` | d2-extra | {money}/month | ماهی {money} |
| `pub.servers.total_partial` | d2-extra | At least {money}/month | حداقل ماهی {money} |
| `pub.servers.loading` | d2-extra | Reading your servers… | در حال بررسی سرورها… |
| `pub.servers.no_key` | d2-extra | No hosting account connected. | هیچ حساب میزبانی وصل نیست. |
| `pub.servers.empty` | d2-extra | No servers on this account. | این حساب سروری ندارد. |
| `pub.servers.partial` | d2-extra | Some servers could not be read. | بعضی سرورها خوانده نشد. |
| `pub.servers.err` | d2-extra | Could not read {provider}. | حساب {provider} خوانده نشد. |
| `pub.servers.cannot_list` | d2-extra | Daal cannot list {provider} servers yet. | دال هنوز نمی‌تواند سرورهای {provider} را نشان دهد. |
| `pub.servers.too_old` | d2-extra | Update Daal to see every server. | برای دیدن همهٔ سرورها، دال را به‌روز کنید. |
| `pub.servers.place.here` | d2-extra | {relay} on this phone | {relay} روی این گوشی |
| `pub.servers.place.here_desktop` | d2-extra | {relay} on this computer | {relay} روی این کامپیوتر |
| `pub.servers.place.setup` | d2-extra | Unfinished setup on this phone | راه‌اندازی نیمه‌کاره روی این گوشی |
| `pub.servers.place.setup_desktop` | d2-extra | Unfinished setup on this computer | راه‌اندازی نیمه‌کاره روی این کامپیوتر |
| `pub.servers.place.this_setup` | d2-extra | From this setup | از همین راه‌اندازی |
| `pub.servers.place.here_spare` | d2-extra | Left from {relay}'s setup | باقی‌مانده از راه‌اندازی {relay} |
| `pub.servers.place.spare` | d2-extra | Second server for {relay} | سرور دوم {relay} |
| `pub.servers.place.elsewhere` | d2-extra | Made by Daal, not on this phone | ساختهٔ دال، روی این گوشی نیست |
| `pub.servers.place.elsewhere_desktop` | d2-extra | Made by Daal, not on this computer | ساختهٔ دال، روی این کامپیوتر نیست |
| `pub.servers.place.not_daal` | d2-extra | Not made by Daal | ساختهٔ دال نیست |
| `pub.servers.place.unknown` | d2-extra | Not on this phone | روی این گوشی نیست |
| `pub.servers.place.unknown_desktop` | d2-extra | Not on this computer | روی این کامپیوتر نیست |
| `pub.servers.place.deleting` | d2-extra | Being deleted | در حال حذف… |
| `pub.servers.since` | d2-extra | {location} · since {date} | {location} · از {date} |
| `pub.servers.price_unknown` | d2-extra | Price unknown | قیمت معلوم نیست |
| `pub.servers.protected` | d2-extra | Protected | قفل حذف |
| `pub.servers.leftovers` | d2-extra | Other things that cost money | هزینه‌های دیگر |
| `pub.servers.clean` | d2-extra | Clean up | حذف همه |
| `pub.servers.not_counted` (F) | d2-extra | Backups, snapshots and traffic are not counted. | هزینهٔ نسخه‌های پشتیبان سرور، اسنپ‌شات‌ها و ترافیک حساب نشده. |
| `pub.servers.one_project` (F) | d2-extra | A Hetzner key sees one project only. | دال با هر کلید دسترسی Hetzner فقط یک پروژه را می‌بیند. |
| `pub.servers.leftover.console` (F) | d2-extra | Remove it in the {provider} console. | از پنل {provider} حذفش کنید. |
| `pub.account.kind.volume` | d2-extra | Disk | دیسک |
| `pub.servers.warn.elsewhere` | d2-extra | It may run a relay elsewhere. Its people lose the connection. | شاید رلهٔ دیگری روی آن باشد. هر کس به آن وصل است قطع می‌شود. |
| `pub.servers.warn.not_daal` | d2-extra | Daal did not make it. Everything on it is erased. | ساختهٔ دال نیست. هرچه رویش هست پاک می‌شود. |
| `pub.servers.delete` | d2-extra | Delete | حذف |
| `pub.servers.delete.title` | d2-extra | Delete {name}? | سرور {name} حذف شود؟ |
| `pub.servers.delete.cost` | d2-extra | Stops {money}/month. This cannot be undone. | ماهی {money} کمتر می‌پردازید. این کار برگشت ندارد. |
| `pub.servers.delete.final` | d2-extra | This cannot be undone. | این کار برگشت ندارد. |
| `pub.servers.delete.go` | d2-extra | Delete server | حذف سرور |
| `pub.servers.result.deleted` | d2-extra | Deleted. | سرور حذف شد. |
| `pub.servers.result.ip_left` | d2-extra | Its address still costs money. | آدرسش هنوز هزینه دارد. |
| `pub.servers.result.gone` | d2-extra | Already gone. | سرور از قبل حذف شده بود. |
| `pub.servers.result.changed` | d2-extra | This server changed. Check again. | این سرور عوض شده. دوباره بررسی کنید. |
| `pub.servers.result.claimed` | d2-extra | A relay on this phone uses it now. | حالا مال رله‌ای روی این گوشی است. |
| `pub.servers.result.claimed_desktop` | d2-extra | A relay on this computer uses it now. | حالا مال رله‌ای روی این کامپیوتر است. |
| `pub.servers.result.protected` | d2-extra | Delete protection is on. | حذف این سرور قفل است. |
| `pub.servers.result.busy` | d2-extra | A change is running. Try again in a minute. | کار دیگری در جریان است. یک دقیقهٔ دیگر دوباره امتحان کنید. |
| `pub.servers.result.failed` | d2-extra | Not deleted. It still costs money. | سرور حذف نشد. هنوز هزینه دارد. |
| `pub.servers.reminder` | d2-extra | {n} servers not on this phone | {n} سرور روی این گوشی نیست |
| `pub.servers.reminder_one` | d2-extra | 1 server not on this phone | یک سرور روی این گوشی نیست |
| `pub.servers.reminder_desktop` | d2-extra | {n} servers not on this computer | {n} سرور روی این کامپیوتر نیست |
| `pub.servers.reminder_one_desktop` | d2-extra | 1 server not on this computer | یک سرور روی این کامپیوتر نیست |
| `pub.danger.rebuild.same.title` | d2-extra | Same place | همین مرکز داده |
| `pub.danger.rebuild.same.action` | d2-extra | Rebuild | ساخت دوباره |
| `pub.danger.rebuild.same.sub` | d2-extra | New address. Same people. | آدرس جدید، همان افراد |
| `pub.relays.destroy.server_reused` | d2-extra | Another relay now uses this server. Daal kept it. | حالا رلهٔ دیگری روی این سرور است. دال حذفش نکرد. |
| `pub.fail.server_reused` | d2-extra | Another relay now uses this server. | حالا رلهٔ دیگری روی این سرور است. |
| `pub.fail.server_in_use` | d2-extra | Another relay on this phone uses this server. | این سرور مال رلهٔ دیگری روی این گوشی است. |
| `pub.fail.server_in_use_desktop` | d2-extra | Another relay on this computer uses this server. | این سرور مال رلهٔ دیگری روی این کامپیوتر است. |

**Rendering notes:**
- The reminder renders as `pub.servers.reminder[_one]` + `sep()` + `pub.servers.total`. This gives the owner's "N servers not on this phone · €X/month". When `unknown > 0`, only the count shows.

**Reused existing keys:**
- `pub.account.loading`, `pub.account.load_failed`, `pub.account.deleting`;
- `pub.account.group.free_leftovers`, `pub.account.delete_confirm`, `pub.account.out.*`, `pub.account.kind.floating_ip`;
- `pub.setup.recover.confirm.title`, `pub.fail.deploy_too_old`;
- `common.cancel`, `common.try_again` (or the existing retry key);
- the existing Details key and the existing Connect key.

**Keys to delete with AccountCheckSheet:** remove only the `pub.account.*` keys that are no longer referenced anywhere (grep before deleting): `pub.account.warn.other_phone`, `pub.account.no_accounts`, `pub.account.confirm.final` (if no other user), and the group headers that were used only there.

---

## 8. Error codes (new)

| code | from | UI line |
|---|---|---|
| `E_SERVER_IN_USE_HERE` | `provision_run` guard | `pub.fail.server_in_use` (+ desktop) |
| `E_ON_THIS_PHONE` | `server_delete` | `pub.servers.result.claimed` |
| `E_HAS_EXTRAS` | take-over | `wiz.pick.fresh.extras` |
| `E_STALE` | `server_delete`, take-over | `pub.servers.result.changed` |
| `E_BUSY` | `server_delete`, take-over | `pub.servers.result.busy` |
| `E_UNSUPPORTED` | `server_delete` | `pub.servers.result.failed` |
| `E_SERVER_REUSED` | decommission / reprovision exit 8 | `pub.relays.destroy.server_reused` / `pub.fail.server_reused` |
| `E_INVALID` (existing or new) | `account_cleanup` with the `server` kind | never reached from the UI |

---

## 9. Harness (commit U5)

**`UI/harness/publisherFake.ts`:**
- **Fakes:**
  - `wizard_servers_overview`, by param `servers`: `mixed` (default) | `empty` | `failed` | `partial` | `nokey` | `usd` (one Hetzner + one Vultr account) | `too_old` | `busy`;
  - `wizard_server_delete`, by param `del`: `deleted` | `gone` | `changed` | `claimed` | `protected` | `failed` | `ip_left`;
  - `wizard_servers_reminder` (param `reminder=show|none`);
  - `wizard_servers_reminder_seen`;
  - `wizard_list_existing_servers` (param `existing=mixed|failed|vultr`);
  - `wizard_discard_empty_draft`;
  - `wizard_account_cleanup`;
  - `wizard_provision_run` accepts `takeOverFrom`.
- **Removed:** `wizard_account_check`.
- **The `mixed` fixture:**
  - relay A (`LIVE_RELAY_ID`) as `here`;
  - `here_setup` (`UNFINISHED_RELAY_ID`);
  - one `daal_elsewhere`;
  - one `not_daal` with backups (price unknown);
  - one `spare`;
  - one protected;
  - one `deleting`;
  - leftovers: one unassigned primary IP, one volume, one Daal orphan floating IP (`can_delete`);
  - two free leftovers.

**`UI/harness/scenarios.ts`:** add the scenarios below with `pub(...)`, plus step helpers `OPEN_SERVERS` (`btn:accounts` → `btn:account-servers`) and `WIZARD_TO_PLAN`.
- `pub-servers`, `pub-servers-empty`, `pub-servers-failed`, `pub-servers-partial`, `pub-servers-nokey`, `pub-servers-too-old`, `pub-servers-two-currencies`, `pub-servers-busy`
- `pub-servers-delete-confirm-elsewhere`, `pub-servers-delete-confirm-notdaal`, `pub-servers-deleted`, `pub-servers-delete-claimed`
- `pub-servers-reminder`
- `pub-wizard-existing`, `pub-wizard-existing-failed`, `pub-wizard-pick-here`, `pub-wizard-pick-here-extras`, `pub-wizard-pick-elsewhere`, `pub-wizard-pick-not-daal`
- `pub-rebuild-same`

Remove `pub-account-check` (~1644), or repoint it to `pub-servers`.

**`UI/harness/scenarios.test.ts` (~26):** add the templated prefixes `servers-` and `server-` if any `btn:` uses a templated id; `account-servers` is already covered by `account-`.

**Then** run `npm run screenshots:fast` and `node tools/screen-words.mjs`.

---

## 10. UI tests (Vitest, rig + injectable APIs)

- **`serversView.test.ts`:**
  - place key per place, with the desktop twin;
  - the sort;
  - totals per currency and `atLeast`;
  - incomplete accounts excluded;
  - `canDeleteRow` ANDs the account flags;
  - reminder text with money and count-only;
  - the confirm lines per place, with and without `saves_cents`.
- **`ServersPage.test.tsx`** (fake `api`):
  - every state row of 6.2.1;
  - no Delete when partial, too old, busy or errored;
  - `here` rows have a chevron and no Delete;
  - protected shows the text and no Delete;
  - the Delete confirm title has the name and the lines follow the place;
  - each result code → its line;
  - a reload after every delete;
  - every Delete disabled while running;
  - `seen` called with the sig only when complete;
  - the leftover Delete only on `can_delete` and it calls `cleanup`;
  - the free-leftovers Clean up confirm calls `cleanup` with all deletable items;
  - nothing is pre-selected.
- **`wizardExisting.test.tsx`** (live mode: `window.__TAURI_INTERNALS__ = {}`, `vi.mock('@tauri-apps/api/core')`):
  - labels render;
  - a failed list → the error line + retry, and retry reloads;
  - Vultr → the section is hidden;
  - `can_pick=false` rows are inert;
  - `this_setup` is picked silently;
  - `here` → the pick sheet with no default and the confirm disabled;
  - Rebuild → `discardEmptyDraft`, then `onRebuildRelay(id)`;
  - Start fresh → Build calls `provisionRun(op, id, relayId)`;
  - `fresh_blocked` extras / address lines;
  - elsewhere / not-Daal confirms set `useExisting` only on confirm;
  - `E_SERVER_IN_USE_HERE` line.
- **`relayRebuild.test.tsx`:** "Same place" sends `rotateExecute(op,'L2',…,{})`; `startMode="L2"` opens on it.
- **`RelayListPage` reminder test:**
  - `show` renders the line; a tap opens the servers view; `show:false` renders nothing; an error renders nothing;
  - the ⋯ `servers` item appears with only an Accounts key.
- **`AccountsPage`:** the `account-servers` row is present when a hosting key exists, and calls `onServers`.
- **Update:**
  - the `wizard_list_existing_servers` stubs in `wizardAccounts.test.tsx:78` and `wizardResume.test.tsx:91` → `{reuse_supported:true, complete:true, servers:[]}`;
  - `publisherAlone.test.tsx:509-515`;
  - delete `accountCheck` / `AccountCheckSheet` tests, moving the still-meaningful cases into `ServersPage.test.tsx`.

---

## 11. Phone checklist rows (append to `docs/phone-checklist.md` as a new section "Server visibility (SV)")

**Devices:**
- spare Sony (wipeable) = "this phone" for destructive rows;
- desktop = "another device";
- main Samsung = read-only rows only (SV-1, SV-2, SV-10).

Every test server is deleted right after its row (memory rule: no idle servers). The row format matches the FT table: `| ID | step | expected | result |`.

| ID | Step | Expected |
|---|---|---|
| SV-1 | Samsung: Accounts → Servers. | Every Hetzner server in the project is listed. Location, created date and monthly price match the Hetzner console (gross, including the IPv4). The top total equals the sum. The Samsung's own relays read "{name} on this phone". |
| SV-2 | Samsung: open Details on one server. | id, type, IPs and price parts are shown. "Backups, snapshots and traffic are not counted." is in the fold only. |
| SV-3 | Desktop: make test relay B. Sony: Accounts → Servers. | B reads "Made by Daal, not on this phone". The desktop shows the Sony's relay as "… not on this computer". |
| SV-4 | Hetzner console: create a plain server C. Sony: Servers. | C reads "Not made by Daal" with its price. |
| SV-5 | Sony: Delete C. | The confirm title is "Delete <C name>?", with two lines (warning, "Stops €X/month…"). After the confirm: "Deleted.", C is gone in the console, the list reloads and the total drops. |
| SV-6 | Sony: Delete B. | Confirm line "It may run a relay elsewhere…". After the delete: B's server, its `daal-relay-<id>` firewall and its one-shot keys are gone in the console. The desktop's relay B soon shows "The server is gone." |
| SV-7 | Console: turn on delete protection on a test server. Sony: Servers. | It shows "Protected" and no Delete. Turn protection off, then delete the server from the console. |
| SV-8 | Sony, airplane mode: Servers. | "Could not read Hetzner." with Try again. No "0 servers", no Delete, no total. Back online, Try again lists everything. |
| SV-9 | Sony: with a not-here server present, clear app data or wait 24 h, then open the Publisher page. | The line "1 server not on this phone · €X/month" shows in the Accounts card. A tap opens Servers. Back on the Publisher page, the line is gone, and it stays gone on reopening until the set of servers changes. |
| SV-10 | Samsung: Publisher page with only its own relays on the account. | No reminder line. |
| SV-11 | Sony: New relay → step 2. | Every server is listed with its label. The Sony's own relay A reads "A on this phone". Nothing is selected. |
| SV-12 | Sony: tap A's server. | The sheet "Use A's server?" opens with no choice selected and the button disabled. Pick "Rebuild A": the Confirm opens A's page with the Danger zone open on "Same place". Cancel there. The draft relay is not left in the relay list. |
| SV-13 | Sony: run the "Same place" rebuild on A to the end. | A has a new server in the same location and a new address. The renew banner appears. A person file renewed from it connects. The old server is gone in the console. |
| SV-14 | Sony: New relay → tap A's server → Start fresh → Build. | A leaves the relay list. The new relay is built on the same server id (console). The console shows a `daal-uses` label on it. Servers lists it once, as "<new> on this phone". A's old files stop working. |
| SV-15 | Desktop (holding a restored backup that still has A): Remove A → "Delete the server too". | The server is NOT deleted: "Another relay now uses this server. Daal kept it." |
| SV-16 | Sony: give a relay a standby address, then New relay → tap that relay's server. | "Start fresh" is replaced by "{relay} has extra addresses. Remove them first." |
| SV-17 | Sony: start a New relay build and kill the app during Build. Reopen → Servers. | That server reads "Unfinished setup on this phone", with no Delete. The wizard resumes with it chosen. |
| SV-18 | Sony, Persian: Servers and the wizard list. | English stand-ins in an RTL layout. Server names, IPs and prices are kept LTR and are not garbled. |
| SV-19 | After the walk. | The console lists no test server, no floating or primary IP and no volume. |

---

## 13. Known limits (stated in the spec doc, not on screen)

- **A Hetzner key sees one project.** Servers in other projects are invisible, and the total can be low. This is said in the Details fold.
- **Servers reused before `daal-uses` existed** stay unlabelled or carry the old relay's label. Another device may call them "Not made by Daal". Deleting them there still requires the warning confirm.
- **A device holding a stale record of relay X** (X taken over elsewhere) still shows X's server as "X on this phone". Its deletes are refused by the exit-8 check (Hetzner). On Vultr the case cannot arise.
- **Prices:** snapshots, traffic and Vultr backups are not priced.
- **Leftover primary IPs, volumes and unlabelled floating IPs** must be removed in the hosting console in v1.
- **Deleting a server that another device uses** leaves that device's relay "gone". Its next health check shows "The server is gone."; the RelayGonePanel follow-up is a separate row.

---

## 14. As built: where the UI differs from the text above (U3-U5)

- **Wizard refusals at Build.** `E_SERVER_IN_USE_HERE`, `E_STALE`, `E_HAS_EXTRAS` and `E_BUSY` from `provision_run` (all refused before anything ran) send the wizard back to the plan step with one line over "Your existing servers" (`data-testid="existing-note"`), and the list is read again there. `E_SETUP_RUNNING` is treated so only on a take-over (the other relay's journal); for the draft's own journal it stays the recovery card's (D1). `E_BUSY` keeps the pick; the others drop it. Any other failure of a take-over build drops `takeOver` (the relay may already be forgotten; the draft journal names the server, so a retry builds on it without naming the relay).
- **A tap on a selected row** un-picks it (and drops a take-over); no confirm.
- **"Same place" (L2)** has nothing to choose, so its sheet opens straight on the typed-name step; its Back is Cancel. `RelayRebuild` tells `onStartClosed` once when the sheet `startMode` opened closes or its rebuild runs; `PublisherPage` then drops `rebuild:'same'` from the view.
- **The reminder** asks `serversReminder(false)` only when the page has a Servers view to open; the effect keys on that boolean, not on the callback.
- **Harness.** The fakes live in `UI/harness/serversFake.ts` (wired into `publisherFake.ts`), with the extra parameter `fresh=extras|address`. Extra scenarios: `pub-servers-more-tools` (replaces `pub-account-check`) and `pub-servers-open-relay` (uses the templated `servers-open-<id>`, so `scenarios.test.ts` knows that prefix). `tools/screenshot-harness.mjs` cannot capture drive scenarios (plain `chrome --screenshot` shoots at first paint and hangs on some pages); the captures were made with `tools/screen-words.mjs`.
