package hetzner

// What serverInfoFromHcloud reads off a Hetzner server answer.
//
// The location tests exist because hcloud-go marks Server.Datacenter
// deprecated and Hetzner stops sending it after 1 July 2026. A client
// that read the region only from the datacenter would then give every
// server an empty region. The JSON test drives the real SDK decoding,
// so it also proves the "location" field of the wire answer reaches us.

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
)

func TestServerInfo_LocationPreferredOverDatacenter(t *testing.T) {
	s := &hcloud.Server{
		ID:         7,
		Name:       "box",
		Location:   &hcloud.Location{Name: "hel1"},
		Datacenter: &hcloud.Datacenter{Name: "fsn1-dc14", Location: &hcloud.Location{Name: "fsn1"}},
	}
	si := serverInfoFromHcloud(s)
	if si.Region != "hel1" || si.Location != "hel1" {
		t.Fatalf("region=%q location=%q, want hel1 from Server.Location", si.Region, si.Location)
	}
}

func TestServerInfo_OnlyDatacenter_StillGivesRegion(t *testing.T) {
	for name, loc := range map[string]*hcloud.Location{
		"no location at all":       nil,
		"an empty location object": {},
	} {
		t.Run(name, func(t *testing.T) {
			s := &hcloud.Server{
				ID: 7, Name: "box", Location: loc,
				Datacenter: &hcloud.Datacenter{Name: "nbg1-dc3", Location: &hcloud.Location{Name: "nbg1"}},
			}
			si := serverInfoFromHcloud(s)
			if si.Region != "nbg1" || si.Location != "nbg1" {
				t.Fatalf("region=%q location=%q, want nbg1 from the datacenter", si.Region, si.Location)
			}
		})
	}
	t.Run("neither", func(t *testing.T) {
		si := serverInfoFromHcloud(&hcloud.Server{ID: 7})
		if si.Region != "" {
			t.Fatalf("region=%q, want empty", si.Region)
		}
	})
}

func TestServerInfo_CreatedPricesProtection(t *testing.T) {
	created := time.Date(2026, 11, 19, 10, 2, 11, 0, time.UTC)
	s := &hcloud.Server{
		ID:           58123401,
		Name:         "daal-fsn1-0011223344556677",
		Status:       hcloud.ServerStatusRunning,
		Created:      created,
		Location:     &hcloud.Location{Name: "fsn1"},
		BackupWindow: "22-02",
		Protection:   hcloud.ServerProtection{Delete: true, Rebuild: true},
		ServerType: &hcloud.ServerType{Name: "cx22", Pricings: []hcloud.ServerTypeLocationPricing{
			{Location: &hcloud.Location{Name: "nbg1"}, Monthly: hcloud.Price{Gross: "9.9900"}},
			{Location: &hcloud.Location{Name: "fsn1"}, Monthly: hcloud.Price{Gross: "4.5100"}},
		}},
		PublicNet: hcloud.ServerPublicNet{
			IPv4:        hcloud.ServerPublicNetIPv4{ID: 777, IP: net.ParseIP("203.0.113.7")},
			FloatingIPs: []*hcloud.FloatingIP{{ID: 888}, nil, {ID: 889}},
		},
		Volumes: []*hcloud.Volume{{ID: 31, Size: 10}, nil, {ID: 32}},
	}
	si := serverInfoFromHcloud(s)
	if !si.Created.Equal(created) {
		t.Errorf("created = %v", si.Created)
	}
	if si.TypeMonthlyGross != "4.5100" || si.Currency != "EUR" {
		t.Errorf("price = %q %q, want the fsn1 entry in EUR", si.TypeMonthlyGross, si.Currency)
	}
	if !si.BackupsOn {
		t.Error("a backup window means backups are on")
	}
	if !si.DeleteProtected || !si.RebuildProtected {
		t.Error("protection flags lost")
	}
	if si.PrimaryIPv4ID != "777" {
		t.Errorf("primary ipv4 id = %q", si.PrimaryIPv4ID)
	}
	if got := si.FloatingIPIDs; len(got) != 2 || got[0] != "888" || got[1] != "889" {
		t.Errorf("floating ip ids = %v", got)
	}
	if len(si.VolumeIDs) != 2 || si.VolumeIDs[0] != "31" || si.VolumeIDs[1] != "32" {
		t.Errorf("volume ids = %v", si.VolumeIDs)
	}
	if len(si.VolumeSizesGB) != 2 || si.VolumeSizesGB[0] != 10 || si.VolumeSizesGB[1] != 0 {
		t.Errorf("volume sizes = %v (parallel to the ids, 0 when the object has no size)", si.VolumeSizesGB)
	}

	t.Run("no price for this location, no backups, no protection, no primary ip", func(t *testing.T) {
		si := serverInfoFromHcloud(&hcloud.Server{
			ID: 1, Location: &hcloud.Location{Name: "ash"},
			ServerType: &hcloud.ServerType{Name: "cx11", Pricings: []hcloud.ServerTypeLocationPricing{
				{Location: &hcloud.Location{Name: "fsn1"}, Monthly: hcloud.Price{Gross: "4.5100"}},
			}},
		})
		if si.TypeMonthlyGross != "" {
			t.Errorf("price = %q, want empty: there is no entry for ash", si.TypeMonthlyGross)
		}
		if si.BackupsOn || si.DeleteProtected || si.RebuildProtected || si.PrimaryIPv4ID != "" {
			t.Errorf("zero values expected, got %+v", si)
		}
	})
}

// The wire answer without "datacenter" (what Hetzner sends after
// 1 July 2026) still yields the region, through the real SDK decoder.
func TestServerInfo_WireAnswerWithoutDatacenter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/servers" {
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "not_found", "message": r.URL.Path}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"servers": []any{map[string]any{
				"id": 42, "name": "box", "status": "running", "created": "2026-11-19T10:02:11+00:00",
				"location": map[string]any{"id": 1, "name": "hel1"},
				"server_type": map[string]any{"id": 1, "name": "cx22", "prices": []any{
					map[string]any{"location": "hel1", "price_monthly": map[string]any{"net": "3.7900", "gross": "4.5100"}},
				}},
				"public_net": map[string]any{
					"ipv4":         map[string]any{"id": 777, "ip": "203.0.113.7"},
					"floating_ips": []any{888},
				},
				"protection": map[string]any{"delete": true, "rebuild": false},
				"volumes":    []any{31},
				"labels":     map[string]any{},
			}},
			"meta": map[string]any{"pagination": map[string]any{"page": 1, "per_page": 50, "last_page": 1, "total_entries": 1}},
		})
	}))
	defer srv.Close()
	c := hcloud.NewClient(hcloud.WithToken("t"), hcloud.WithEndpoint(srv.URL))

	live := &liveClient{c: c}
	got, err := live.ServerList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d servers", len(got))
	}
	si := got[0]
	if si.Region != "hel1" || si.TypeMonthlyGross != "4.5100" || si.PrimaryIPv4ID != "777" ||
		!si.DeleteProtected || si.Created.Unix() != time.Date(2026, 11, 19, 10, 2, 11, 0, time.UTC).Unix() ||
		len(si.FloatingIPIDs) != 1 || len(si.VolumeIDs) != 1 {
		t.Fatalf("server info = %+v", si)
	}

	listing := &ListingClient{c: c}
	entries, err := listing.ListServers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Region != "hel1" {
		t.Fatalf("list-servers entries = %+v", entries)
	}
}

// The three extra reads of the account list, through the real SDK
// decoder: the price list, primary IPs and volumes.
func TestLiveClient_AccountListReads(t *testing.T) {
	page := map[string]any{"pagination": map[string]any{"page": 1, "per_page": 50, "last_page": 1, "total_entries": 1}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/pricing":
			_ = json.NewEncoder(w).Encode(map[string]any{"pricing": map[string]any{
				"currency": "EUR", "vat_rate": "19.00",
				"primary_ips": []any{map[string]any{"type": "ipv4", "prices": []any{
					map[string]any{"location": "fsn1", "price_monthly": map[string]any{"net": "0.5000", "gross": "0.5950"}},
				}}},
				"floating_ips": []any{map[string]any{"type": "ipv4", "prices": []any{
					map[string]any{"location": "fsn1", "price_monthly": map[string]any{"net": "3.0000", "gross": "3.5700"}},
				}}},
				"server_backup": map[string]any{"percentage": "20.00"},
				"volume":        map[string]any{"price_per_gb_month": map[string]any{"net": "0.0440", "gross": "0.0524"}},
			}})
		case "/primary_ips":
			_ = json.NewEncoder(w).Encode(map[string]any{"primary_ips": []any{
				map[string]any{"id": 2, "name": "primary_ip-2", "ip": "198.51.100.4", "type": "ipv4", "assignee_id": nil,
					"auto_delete": false, "created": "2026-10-01T00:00:00+00:00", "location": map[string]any{"id": 1, "name": "nbg1"}},
				map[string]any{"id": 3, "name": "primary_ip-3", "ip": "203.0.113.7", "type": "ipv4", "assignee_id": 42,
					"assignee_type": "server", "auto_delete": true, "location": map[string]any{"id": 1, "name": "fsn1"}},
			}, "meta": page})
		case "/volumes":
			_ = json.NewEncoder(w).Encode(map[string]any{"volumes": []any{
				map[string]any{"id": 31, "name": "data", "server": 42, "size": 10, "location": map[string]any{"id": 1, "name": "fsn1"}},
				map[string]any{"id": 32, "name": "old", "server": nil, "size": 50, "location": map[string]any{"id": 1, "name": "fsn1"}},
			}, "meta": page})
		default:
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "not_found", "message": r.URL.Path}})
		}
	}))
	defer srv.Close()
	live := &liveClient{c: hcloud.NewClient(hcloud.WithToken("t"), hcloud.WithEndpoint(srv.URL))}
	ctx := context.Background()

	pr, err := live.AccountPricing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if pr.PrimaryIPMonthly["ipv4"]["fsn1"] != "0.5950" || pr.FloatingIPMonthly["ipv4"]["fsn1"] != "3.5700" ||
		pr.BackupPercentage != "20.00" || pr.VolumePerGBMonthly != "0.0524" {
		t.Fatalf("pricing = %+v (gross amounts expected)", pr)
	}

	pips, err := live.PrimaryIPList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(pips) != 2 || pips[0].AssigneeID != "" || pips[0].Location != "nbg1" || pips[0].Type != "ipv4" ||
		pips[1].AssigneeID != "42" || !pips[1].AutoDelete {
		t.Fatalf("primary ips = %+v", pips)
	}

	vols, err := live.VolumeList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(vols) != 2 || vols[0].ServerID != "42" || vols[0].SizeGB != 10 || vols[1].ServerID != "" || vols[1].Location != "fsn1" {
		t.Fatalf("volumes = %+v", vols)
	}
}
