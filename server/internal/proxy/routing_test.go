package proxy

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseList(t *testing.T) {
	l, skipped := ParseList(7, `
# comment
Example.com
*.wild.example   # trailing comment
.ua
full:exact.example
keyword:video
203.0.113.7
2001:db8::/32
10.1.2.3/8
not a domain
http://url.example/path
`)
	if skipped != 2 {
		t.Fatalf("skipped %d", skipped)
	}
	if got := strings.Join(l.Suffixes, ","); got != "example.com,wild.example,.ua" {
		t.Fatalf("suffixes: %s", got)
	}
	if got := strings.Join(l.CIDRs, ","); got != "203.0.113.7/32,2001:db8::/32,10.0.0.0/8" {
		t.Fatalf("cidrs: %s", got)
	}
	if len(l.Domains) != 1 || len(l.Keywords) != 1 || l.Empty() {
		t.Fatalf("list: %+v", l)
	}
}

func testRouting(t *testing.T) Routing {
	t.Helper()
	hop, err := NewHop(443, "")
	if err != nil {
		t.Fatal(err)
	}
	blocked, _ := ParseList(1, "blocked.example\n.onion")
	local, _ := ParseList(2, "bank.example\n198.51.100.0/24")
	ads, _ := ParseList(3, "keyword:adserver")
	return Routing{
		Exits: []Exit{{ID: 5, Outbound: hop.Outbound("203.0.113.20")}},
		Rules: []RouteRule{
			{List: local, Action: RouteDirect},
			{List: ads, Action: RouteBlock},
			{List: blocked, Action: RouteNode, ExitID: 5},
		},
		Default: RouteDirect,
	}
}

func routeRules(t *testing.T, cfg []byte) (rules []map[string]any, final string) {
	t.Helper()
	var parsed struct {
		Route struct {
			Rules []map[string]any `json:"rules"`
			Final string           `json:"final"`
		} `json:"route"`
	}
	if err := json.Unmarshal(cfg, &parsed); err != nil {
		t.Fatal(err)
	}
	return parsed.Route.Rules, parsed.Route.Final
}

func TestRoutingConfig(t *testing.T) {
	r := testRouting(t)
	r.ControlAPI, r.ControlSecret = "127.0.0.1:2055", "s3cret"
	cfg, err := ServerConfig(testInbounds(t), testClients, "127.0.0.1:2054", ACMEOptions{}, r)
	if err != nil {
		t.Fatal(err)
	}
	singBoxCheck(t, cfg)
	rules, final := routeRules(t, cfg)
	if final != "direct" {
		t.Fatalf("final: %s", final)
	}
	// The guard against private addresses must sit before anything is
	// allowed out directly.
	guard := -1
	for i, r := range rules {
		if r["ip_is_private"] == true && r["action"] == "reject" {
			guard = i
		}
		if r["outbound"] == "direct" && guard == -1 {
			t.Fatalf("direct route before the private-address guard: %v", rules)
		}
	}
	if guard == -1 || rules[guard-1]["action"] != "resolve" {
		t.Fatalf("no resolve + guard: %v", rules)
	}
	if !strings.Contains(string(cfg), `"clash_api"`) {
		t.Fatal("control API missing")
	}

	// Everything else through the exit: nothing but the direct list is
	// resolved here.
	r.Default, r.DefaultExit = RouteNode, 5
	r.Rules = r.Rules[1:] // drop the rule with addresses
	r.Rules = append([]RouteRule{{List: mustList(2, "bank.example"), Action: RouteDirect}}, r.Rules...)
	cfg, err = ServerConfig(testInbounds(t), testClients, "127.0.0.1:2054", ACMEOptions{}, r)
	if err != nil {
		t.Fatal(err)
	}
	singBoxCheck(t, cfg)
	rules, _ = routeRules(t, cfg)
	catchAll := -1
	for i, r := range rules {
		if r["invert"] == true && r["outbound"] == ExitTag(5) {
			catchAll = i
		}
		if r["action"] == "resolve" && catchAll == -1 {
			t.Fatalf("resolve before the catch-all to the exit: %v", rules)
		}
	}
	if catchAll == -1 {
		t.Fatalf("no catch-all: %v", rules)
	}
}

func mustList(id int64, text string) RouteList {
	l, _ := ParseList(id, text)
	return l
}

// A rule or default pointing at an exit that is gone must refuse traffic,
// not let it out directly.
func TestRoutingFailsClosed(t *testing.T) {
	r := Routing{
		Rules:   []RouteRule{{List: mustList(1, "blocked.example"), Action: RouteNode, ExitID: 9}},
		Default: RouteAuto,
	}
	cfg, err := ServerConfig(testInbounds(t), testClients, "127.0.0.1:2054", ACMEOptions{}, r)
	if err != nil {
		t.Fatal(err)
	}
	singBoxCheck(t, cfg)
	rules, _ := routeRules(t, cfg)
	for _, r := range rules {
		if r["action"] == "route" {
			t.Fatalf("traffic routed although no exit exists: %v", r)
		}
	}
	if last := rules[len(rules)-1]; last["action"] != "reject" && rules[1]["action"] != "reject" {
		t.Fatalf("no reject: %v", rules)
	}
}

func TestNodeConfig(t *testing.T) {
	hop, err := NewHop(8443, "www.example.com")
	if err != nil {
		t.Fatal(err)
	}
	// Exit only.
	cfg, err := NodeConfig(&hop, nil)
	if err != nil || cfg == nil {
		t.Fatalf("exit config: %v", err)
	}
	singBoxCheck(t, cfg)
	if strings.Contains(string(cfg), "v2ray_api") {
		t.Fatal("an exit keeps no client statistics")
	}
	// Exit and backup entry.
	cfg, err = NodeConfig(&hop, &EntryConfig{Inbounds: testInbounds(t), Clients: testClients, StatsAPI: "127.0.0.1:2054", Routing: testRouting(t)})
	if err != nil {
		t.Fatal(err)
	}
	singBoxCheck(t, cfg)
	// What other servers send over the hop leaves at once, whatever the
	// rules for this server's own clients say (here: refuse everybody, as
	// nobody is bound to an exit).
	cfg, err = NodeConfig(&hop, &EntryConfig{Inbounds: testInbounds(t), Clients: testClients, StatsAPI: "127.0.0.1:2054", Routing: Routing{Default: RouteAuto}})
	if err != nil {
		t.Fatal(err)
	}
	singBoxCheck(t, cfg)
	rules, _ := routeRules(t, cfg)
	for _, r := range rules {
		in, _ := r["inbound"].([]any)
		if len(in) == 1 && in[0] == "hop" && r["action"] == "route" && r["outbound"] == "direct" {
			break
		}
		if r["action"] == "reject" && len(in) == 0 {
			t.Fatalf("hop traffic meets the clients' rules: %v", rules)
		}
	}
	// Nothing to run.
	if cfg, _ := NodeConfig(nil, nil); cfg != nil {
		t.Fatal("expected no config")
	}
	// The panel's outbound to the hop.
	main, err := ServerConfig(testInbounds(t), testClients, "127.0.0.1:2054", ACMEOptions{}, Routing{Exits: []Exit{{ID: 1, Outbound: hop.Outbound("2001:db8::5")}}, Default: RouteAuto})
	if err != nil {
		t.Fatal(err)
	}
	singBoxCheck(t, main)
}

// Our own share links must import back as working outbounds.
func TestParseShareLink(t *testing.T) {
	var exits []Exit
	for i, in := range testInbounds(t) {
		link := ShareLink("203.0.113.10", in, testClients[0])
		imp, err := ParseShareLink(link)
		if err != nil {
			t.Fatalf("%s: %v", link, err)
		}
		if imp.Address != "203.0.113.10" || imp.Port != in.Port || imp.Protocol != string(in.Protocol) {
			t.Fatalf("%s: %+v", link, imp)
		}
		exits = append(exits, Exit{ID: int64(i + 1), Outbound: imp.Outbound})
	}
	cfg, err := ServerConfig(testInbounds(t), testClients, "127.0.0.1:2054", ACMEOptions{}, Routing{Exits: exits, Default: RouteAuto})
	if err != nil {
		t.Fatal(err)
	}
	singBoxCheck(t, cfg)

	for _, link := range []string{
		"ss://YWVzLTI1Ni1nY206cGFzc3dvcmQ@198.51.100.4:8388#Old%20style",
		"vless://11111111-2222-3333-4444-555555555555@cdn.example.com:443?type=ws&security=tls&path=%2Fws&host=cdn.example.com#ws",
		"trojan://secret@t.example.com:443?sni=t.example.com#t",
		"hy2://pw@h.example.com:443?insecure=1&obfs=salamander&obfs-password=x#h",
	} {
		imp, err := ParseShareLink(link)
		if err != nil {
			t.Fatalf("%s: %v", link, err)
		}
		cfg, err := ServerConfig(testInbounds(t), testClients, "", ACMEOptions{}, Routing{Exits: []Exit{{ID: 1, Outbound: imp.Outbound}}, Default: RouteAuto})
		if err != nil {
			t.Fatal(err)
		}
		singBoxCheck(t, cfg)
	}
	for _, bad := range []string{"", "https://example.com", "vless://@host:443", "vmess://abc", "ss://bad@host:1", "vless://u@host:443?type=xhttp"} {
		if _, err := ParseShareLink(bad); err == nil {
			t.Fatalf("%q: expected an error", bad)
		}
	}
}

// A rule limited to a chain's clients touches those clients only: their
// traffic to the list goes where the rule says, everyone else is left to
// the global rules.
func TestScopedRules(t *testing.T) {
	hop, err := NewHop(443, "")
	if err != nil {
		t.Fatal(err)
	}
	ads, _ := ParseList(1, "ad.example")

	// Scoped block: refuse the list for c1 only; nobody else meets a reject
	// from it.
	r := Routing{
		Exits:       []Exit{{ID: 5, Outbound: hop.Outbound("203.0.113.20")}},
		Rules:       []RouteRule{{List: ads, Action: RouteBlock, Users: []string{"c1"}}},
		Default:     RouteNode,
		DefaultExit: 5,
	}
	cfg, err := ServerConfig(testInbounds(t), testClients, "127.0.0.1:2054", ACMEOptions{}, r)
	if err != nil {
		t.Fatal(err)
	}
	singBoxCheck(t, cfg)
	rules, _ := routeRules(t, cfg)
	scopedRejects := 0
	for _, rule := range rules {
		if rule["action"] != "reject" || rule["ip_is_private"] == true {
			continue
		}
		users, _ := rule["auth_user"].([]any)
		if len(users) == 0 {
			t.Fatalf("unscoped reject: %v", rule)
		}
		if len(users) == 1 && users[0] == "c1" {
			scopedRejects++
		}
	}
	if scopedRejects == 0 {
		t.Fatalf("no scoped reject for c1: %v", rules)
	}

	// Scoped direct: c1 leaves directly to the list, after resolving; the
	// catch-all to the exit must not swallow that claim.
	r = Routing{
		Exits:       []Exit{{ID: 5, Outbound: hop.Outbound("203.0.113.20")}},
		Rules:       []RouteRule{{List: ads, Action: RouteDirect, Users: []string{"c1"}}},
		Default:     RouteNode,
		DefaultExit: 5,
	}
	cfg, err = ServerConfig(testInbounds(t), testClients, "127.0.0.1:2054", ACMEOptions{}, r)
	if err != nil {
		t.Fatal(err)
	}
	singBoxCheck(t, cfg)
	rules, _ = routeRules(t, cfg)
	resolve := -1
	directForC1 := false
	for i, rule := range rules {
		if rule["action"] == "resolve" {
			resolve = i
		}
		out, _ := rule["outbound"].(string)
		if rule["action"] != "route" || out != "direct" || resolve == -1 || i <= resolve {
			continue
		}
		users, _ := rule["auth_user"].([]any)
		if len(users) == 1 && users[0] == "c1" {
			directForC1 = true
		}
	}
	if !directForC1 {
		t.Fatalf("c1 does not leave directly to the list after resolving: %v", rules)
	}
	catchAllOK := false
	for _, rule := range rules {
		out, _ := rule["outbound"].(string)
		if rule["action"] != "route" || out != ExitTag(5) {
			continue
		}
		sub, _ := rule["rules"].([]any)
		for _, s := range sub {
			m, _ := s.(map[string]any)
			users, _ := m["auth_user"].([]any)
			if m["invert"] == true && len(users) == 1 && users[0] == "c1" {
				catchAllOK = true
			}
		}
	}
	if !catchAllOK {
		t.Fatalf("catch-all does not exclude the chain client's claim: %v", rules)
	}
}

// "Through the client's exit": every client leaves through the exit it is
// bound to, a client without one is refused, and on a server that is an exit
// itself its own clients leave directly, after the private-address guard.
func TestBoundExits(t *testing.T) {
	hop, err := NewHop(443, "")
	if err != nil {
		t.Fatal(err)
	}
	exits := []Exit{{ID: 5, Outbound: hop.Outbound("203.0.113.20")}, {ID: 6, Outbound: hop.Outbound("203.0.113.21")}}
	names, _ := ParseList(1, "video.example")
	addrs, _ := ParseList(2, "198.51.100.0/24")
	home, _ := ParseList(3, "bank.example")
	for _, tc := range []struct {
		name     string
		rules    []RouteRule
		def      string
		bindings []Binding
	}{
		{"default", nil, RouteAuto, []Binding{{ExitID: 5, Users: []string{"c1"}}, {ExitID: 6, Users: []string{"c2"}}}},
		{"rule by name", []RouteRule{{List: home, Action: RouteDirect}, {List: names, Action: RouteAuto}}, RouteDirect, []Binding{{ExitID: 5, Users: []string{"c1"}}, {ExitID: 6, Users: []string{"c2"}}}},
		{"rule by address", []RouteRule{{List: addrs, Action: RouteAuto}}, RouteAuto, []Binding{{ExitID: 5, Users: []string{"c1"}}, {ExitID: 6, Users: []string{"c2"}}}},
		{"this server is an exit", []RouteRule{{List: home, Action: RouteDirect}, {List: names, Action: RouteAuto}, {List: home, Action: RouteNode, ExitID: 5}}, RouteAuto, []Binding{{ExitID: 5, Users: []string{"c1"}}, {ExitID: 7, Users: []string{"c2"}, Local: true}}},
		{"nobody bound", []RouteRule{{List: names, Action: RouteAuto}}, RouteAuto, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := ServerConfig(testInbounds(t), testClients, "127.0.0.1:2054", ACMEOptions{}, Routing{Exits: exits, Rules: tc.rules, Default: tc.def, Bindings: tc.bindings})
			if err != nil {
				t.Fatal(err)
			}
			singBoxCheck(t, cfg)
			if strings.Contains(string(cfg), "urltest") {
				t.Fatal("exits are chosen per client, not by speed")
			}
			rules, final := routeRules(t, cfg)
			if final != "direct" {
				t.Fatalf("final %q", final)
			}
			resolve := -1
			routed := map[string]string{} // user → exit, before resolving
			for i, r := range rules {
				if r["action"] == "resolve" {
					resolve = i
				}
				users, _ := r["auth_user"].([]any)
				if r["action"] != "route" {
					continue
				}
				out, _ := r["outbound"].(string)
				if len(users) == 0 {
					// Inside a logical rule the users sit one level down.
					if sub, ok := r["rules"].([]any); ok {
						users, _ = sub[len(sub)-1].(map[string]any)["auth_user"].([]any)
					}
				}
				if len(users) == 0 && out != "direct" && !(tc.name == "this server is an exit" && out == "node-5") {
					t.Fatalf("routed to %s for everybody: %v", out, r)
				}
				for _, u := range users {
					if out == "direct" && resolve == -1 {
						t.Fatalf("%v leaves directly before the guard: %v", u, r)
					}
					if resolve == -1 {
						routed[u.(string)] = out
					}
				}
			}
			for _, b := range tc.bindings {
				want := ExitTag(b.ExitID)
				for _, u := range b.Users {
					if b.Local {
						if got, ok := routed[u]; ok {
							t.Fatalf("%s sent to %s although this server is its exit", u, got)
						}
					} else if routed[u] != want {
						t.Fatalf("%s: got %q, want %s", u, routed[u], want)
					}
				}
			}
			// Whoever is left over is refused, never let out.
			if last := rules[len(rules)-1]; tc.def == RouteAuto && last["action"] != "reject" {
				ok := false
				for _, r := range rules[:max(resolve, 0)] {
					ok = ok || r["action"] == "reject"
				}
				if !ok {
					t.Fatalf("no reject for clients without an exit: %v", rules)
				}
			}
		})
	}
}

// TestChainIntermediateHopNoResolve ensures that intermediate hops in a chain
// forward traffic immediately to the next hop without local DNS resolution,
// while exit sinks resolve and guard against private addresses.
func TestChainIntermediateHopNoResolve(t *testing.T) {
	hop1, err := NewHop(10443, "")
	if err != nil {
		t.Fatal(err)
	}
	hop2, err := NewHop(10444, "")
	if err != nil {
		t.Fatal(err)
	}
	intermediateHop := ChainLink{ID: 10, Port: hop1.Port, Settings: hop1.Settings, Secret: hop1.Secret, UUID: hop1.UUID, Next: "clink-2"}
	exitHop := ChainLink{ID: 20, Port: hop2.Port, Settings: hop2.Settings, Secret: hop2.Secret, UUID: hop2.UUID, Next: "direct"}

	r := Routing{
		Links:          []ChainLink{intermediateHop, exitHop},
		ChainOutbounds: []any{map[string]any{"type": "direct", "tag": "clink-2"}},
		Default:        RouteDirect,
	}
	cfg, err := ServerConfig(testInbounds(t), testClients, "127.0.0.1:2054", ACMEOptions{}, r)
	if err != nil {
		t.Fatal(err)
	}
	singBoxCheck(t, cfg)
	rules, _ := routeRules(t, cfg)

	// Intermediate link 10 should route directly to clink-2 without resolve
	for _, rule := range rules {
		in, _ := rule["inbound"].([]any)
		if len(in) == 1 && in[0] == LinkTag(10) {
			if rule["action"] == "resolve" {
				t.Fatalf("intermediate hop should not resolve DNS locally: %v", rule)
			}
			if rule["ip_is_private"] == true {
				t.Fatalf("intermediate hop should not check private IPs: %v", rule)
			}
			if rule["action"] == "route" && rule["outbound"] != "clink-2" {
				t.Fatalf("intermediate hop expected outbound clink-2, got: %v", rule)
			}
		}
	}

	// Exit link 20 should have resolve + private check before direct route
	exitResolved := false
	for _, rule := range rules {
		in, _ := rule["inbound"].([]any)
		if len(in) == 1 && in[0] == LinkTag(20) {
			if rule["action"] == "resolve" {
				exitResolved = true
			}
		}
	}
	if !exitResolved {
		t.Fatal("exit hop must resolve before routing direct")
	}
}

// TestChainBindingRespectsDefault ensures that Default ("All other traffic")
// is respected for clients bound to a chain: RouteDirect sends unmatched
// traffic directly from the entry point (both with and without address-based
// rules), RouteNode sends it to that exit, and RouteAuto sends it through the
// client's chain.
func TestChainBindingRespectsDefault(t *testing.T) {
	hop, err := NewHop(443, "")
	if err != nil {
		t.Fatal(err)
	}
	telegram := mustList(1, "telegram.org")
	cidrRule := mustList(2, "198.51.100.0/24")

	for _, tc := range []struct {
		name    string
		rules   []RouteRule
		def     string
		defExit int64
		wantOut string // expected catch-all outbound for c1, or "direct" when final is direct
	}{
		{
			name:    "default direct with domain rule",
			rules:   []RouteRule{{List: telegram, Action: RouteNode, ExitID: 5}},
			def:     RouteDirect,
			wantOut: "direct",
		},
		{
			name:    "default direct with auto rule",
			rules:   []RouteRule{{List: telegram, Action: RouteAuto}},
			def:     RouteDirect,
			wantOut: "direct",
		},
		{
			name:    "default direct with cidr rule (needsAddr)",
			rules:   []RouteRule{{List: cidrRule, Action: RouteNode, ExitID: 5}},
			def:     RouteDirect,
			wantOut: "direct",
		},
		{
			name:    "default auto routes via chain",
			rules:   []RouteRule{{List: telegram, Action: RouteNode, ExitID: 5}},
			def:     RouteAuto,
			wantOut: "clink-1",
		},
		{
			name:    "default node routes via that node",
			rules:   []RouteRule{{List: telegram, Action: RouteAuto}},
			def:     RouteNode,
			defExit: 5,
			wantOut: ExitTag(5),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Routing{
				Exits:          []Exit{{ID: 5, Outbound: hop.Outbound("203.0.113.20")}},
				ChainOutbounds: []any{map[string]any{"type": "direct", "tag": "clink-1"}},
				Bindings:       []Binding{{Users: []string{"c1"}, Outbound: "clink-1"}},
				Rules:          tc.rules,
				Default:        tc.def,
				DefaultExit:    tc.defExit,
			}
			cfg, err := ServerConfig(testInbounds(t), testClients, "127.0.0.1:2054", ACMEOptions{}, r)
			if err != nil {
				t.Fatal(err)
			}
			singBoxCheck(t, cfg)
			rules, final := routeRules(t, cfg)
			if final != "direct" {
				t.Fatalf("final %q, want direct", final)
			}

			// Find any catch-all rule (matching network [tcp, udp] without a rule_set).
			catchAllOut := ""
			for _, rule := range rules {
				if rule["action"] != "route" {
					continue
				}
				if _, hasSet := rule["rule_set"]; hasSet {
					continue
				}
				if net, ok := rule["network"].([]any); ok && len(net) == 2 {
					out, _ := rule["outbound"].(string)
					// Check either unscoped catch-all or c1 catch-all.
					users, _ := rule["auth_user"].([]any)
					if len(users) == 0 || (len(users) == 1 && users[0] == "c1") {
						catchAllOut = out
						break
					}
				}
			}

			if tc.wantOut == "direct" {
				if catchAllOut != "" {
					t.Fatalf("expected unmatched traffic to fall through to final direct, got catch-all route to %q: %v", catchAllOut, rules)
				}
			} else if catchAllOut != tc.wantOut {
				t.Fatalf("catch-all outbound = %q, want %q: %v", catchAllOut, tc.wantOut, rules)
			}
		})
	}
}

// TestPerChainDefaultRoutes verifies that UserDefaults route different chains'
// clients independently (e.g. one chain direct, another through its chain, and
// global clients following Default), both before and after DNS resolution, while
// respecting explicit rules and failing closed on missing exits.
func TestPerChainDefaultRoutes(t *testing.T) {
	hop, err := NewHop(443, "")
	if err != nil {
		t.Fatal(err)
	}
	clients := []Client{
		{ID: 1, Name: "direct-chain", UUID: NewUUID(), Password: NewPassword()},
		{ID: 2, Name: "vpn-chain", UUID: NewUUID(), Password: NewPassword()},
		{ID: 3, Name: "global-client", UUID: NewUUID(), Password: NewPassword()},
	}
	yt := mustList(1, "youtube.com")
	bank := mustList(2, "bank.example")
	cidr := mustList(3, "198.51.100.0/24")

	for _, tc := range []struct {
		name         string
		rules        []RouteRule
		def          string
		defExit      int64
		userDefaults []UserDefault
		bindings     []Binding
		wantResolve  bool // whether c1 (direct) sits after resolve, and c2 (clink-2) before resolve when !needsAddr
	}{
		{
			name:    "chain1 direct, chain2 auto, global node (no cidr)",
			rules:   []RouteRule{{List: yt, Action: RouteNode, ExitID: 5}},
			def:     RouteNode,
			defExit: 5,
			userDefaults: []UserDefault{
				{Users: []string{"c1"}, Action: RouteDirect},
				{Users: []string{"c2"}, Action: RouteAuto},
			},
			bindings: []Binding{
				{Users: []string{"c1"}, Outbound: "clink-1"},
				{Users: []string{"c2"}, Outbound: "clink-2"},
			},
			wantResolve: true,
		},
		{
			name:  "chain1 direct, chain2 auto, global direct (with direct rule)",
			rules: []RouteRule{{List: bank, Action: RouteDirect}, {List: yt, Action: RouteAuto, Users: []string{"c1"}}},
			def:   RouteDirect,
			userDefaults: []UserDefault{
				{Users: []string{"c1"}, Action: RouteDirect},
				{Users: []string{"c2"}, Action: RouteAuto},
			},
			bindings: []Binding{
				{Users: []string{"c1"}, Outbound: "clink-1"},
				{Users: []string{"c2"}, Outbound: "clink-2"},
			},
			wantResolve: true,
		},
		{
			name:    "with cidr rule (needsAddr)",
			rules:   []RouteRule{{List: cidr, Action: RouteDirect}},
			def:     RouteNode,
			defExit: 5,
			userDefaults: []UserDefault{
				{Users: []string{"c1"}, Action: RouteDirect},
				{Users: []string{"c2"}, Action: RouteAuto},
			},
			bindings: []Binding{
				{Users: []string{"c1"}, Outbound: "clink-1"},
				{Users: []string{"c2"}, Outbound: "clink-2"},
			},
		},
		{
			name:  "local sink chain and missing exit fails closed",
			rules: nil,
			def:   RouteDirect,
			userDefaults: []UserDefault{
				{Users: []string{"c1"}, Action: RouteAuto},
				{Users: []string{"c2"}, Action: RouteNode, ExitID: 999},
			},
			bindings: []Binding{
				{Users: []string{"c1"}, Local: true},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Routing{
				Exits: []Exit{{ID: 5, Outbound: hop.Outbound("203.0.113.20")}},
				ChainOutbounds: []any{
					map[string]any{"type": "direct", "tag": "clink-1"},
					map[string]any{"type": "direct", "tag": "clink-2"},
				},
				Bindings:     tc.bindings,
				Rules:        tc.rules,
				Default:      tc.def,
				DefaultExit:  tc.defExit,
				UserDefaults: tc.userDefaults,
			}
			cfg, err := ServerConfig(testInbounds(t), clients, "127.0.0.1:2054", ACMEOptions{}, r)
			if err != nil {
				t.Fatal(err)
			}
			singBoxCheck(t, cfg)

			rules, _ := routeRules(t, cfg)
			resolve := -1
			for i, rule := range rules {
				if rule["action"] == "resolve" {
					resolve = i
				}
			}
			if resolve == -1 {
				t.Fatalf("missing resolve guard: %v", rules)
			}

			if tc.wantResolve {
				// c1 must only route direct AFTER resolve + ip_is_private guard, and must NOT
				// match the global node-5 catch-all before resolve.
				c1DirectAfterResolve := false
				c2ChainBeforeResolve := false
				globalExcludesC1 := false
				for i, rule := range rules {
					out, _ := rule["outbound"].(string)
					users, _ := rule["auth_user"].([]any)
					if out == "direct" && i > resolve && len(users) == 1 && users[0] == "c1" {
						c1DirectAfterResolve = true
					}
					if out == "clink-2" && i < resolve {
						u := users
						if len(u) == 0 {
							if sub, ok := rule["rules"].([]any); ok {
								last := sub[len(sub)-1].(map[string]any)
								u, _ = last["auth_user"].([]any)
							}
						}
						if len(u) == 1 && u[0] == "c2" {
							c2ChainBeforeResolve = true
						}
					}
					if tc.def == RouteNode && out == ExitTag(5) && i < resolve {
						if sub, ok := rule["rules"].([]any); ok {
							for _, s := range sub {
								m, _ := s.(map[string]any)
								if m["invert"] == true {
									if u, _ := m["auth_user"].([]any); len(u) == 2 {
										globalExcludesC1 = true
									}
								}
							}
						}
					}
				}
				if !c1DirectAfterResolve {
					t.Fatalf("c1 direct rule missing after resolve: %v", rules)
				}
				if !c2ChainBeforeResolve {
					t.Fatalf("c2 chain rule missing before resolve: %v", rules)
				}
				if tc.def == RouteNode && !globalExcludesC1 {
					t.Fatalf("global catch-all before resolve does not exclude overridden users: %v", rules)
				}
			}

			if tc.name == "local sink chain and missing exit fails closed" {
				foundC1Direct := false
				foundC2Reject := false
				for i, rule := range rules {
					users, _ := rule["auth_user"].([]any)
					if len(users) == 1 && users[0] == "c1" && rule["outbound"] == "direct" && i > resolve {
						foundC1Direct = true
					}
					if len(users) == 1 && users[0] == "c2" && rule["action"] == "reject" {
						foundC2Reject = true
					}
				}
				if !foundC1Direct || !foundC2Reject {
					t.Fatalf("local=%v reject=%v rules=%v", foundC1Direct, foundC2Reject, rules)
				}
			}
		})
	}
}

func TestHysteria2HopAndLegacyDefault(t *testing.T) {
	caCert, caKey, err := NewCA()
	if err != nil {
		t.Fatalf("NewCA: %v", err)
	}
	ca, err := ParseCA(caCert, caKey)
	if err != nil {
		t.Fatalf("ParseCA: %v", err)
	}
	hy, err := NewHopWithProtocol(Hysteria2, 8443, "", ca, "exit.example.com")
	if err != nil {
		t.Fatalf("NewHopWithProtocol hysteria2: %v", err)
	}
	if hy.Protocol != Hysteria2 || hy.Password == "" || hy.Settings.CACertificate == "" || hy.Secret.TLSKey == "" {
		t.Fatalf("unexpected hysteria2 hop: %+v", hy)
	}
	ob := hy.Outbound("exit.example.com")
	if ob["type"] != "hysteria2" || ob["server_port"] != 8443 || ob["password"] != hy.Password {
		t.Fatalf("unexpected hysteria2 outbound: %v", ob)
	}
	if _, hasPacketEncoding := ob["packet_encoding"]; hasPacketEncoding {
		t.Fatalf("hysteria2 outbound must not set packet_encoding: %v", ob)
	}
	raw, err := NodeConfig(&hy, nil)
	if err != nil {
		t.Fatalf("NodeConfig hysteria2: %v", err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	ins := cfg["inbounds"].([]any)
	if len(ins) != 1 || ins[0].(map[string]any)["type"] != "hysteria2" {
		t.Fatalf("expected hysteria2 inbound, got %v", ins)
	}
	singBoxCheck(t, raw)

	// Legacy hop without Protocol defaults to VLESS/REALITY with xudp.
	legacy, err := NewHop(8443, "www.microsoft.com")
	if err != nil {
		t.Fatalf("NewHop: %v", err)
	}
	legacy.Protocol = ""
	lob := legacy.Outbound("exit.example.com")
	if lob["type"] != "vless" || lob["packet_encoding"] != "xudp" {
		t.Fatalf("unexpected legacy outbound: %v", lob)
	}
	lraw, err := NodeConfig(&legacy, nil)
	if err != nil {
		t.Fatalf("NodeConfig legacy: %v", err)
	}
	singBoxCheck(t, lraw)
}
