package core

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"log"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Portunus-org/Portunus/server/internal/agent"
	"github.com/Portunus-org/Portunus/server/internal/proxy"
	"github.com/Portunus-org/Portunus/server/internal/singbox"
	"golang.org/x/net/dns/dnsmessage"
)

// The domain-change tests run a real agent next to the panel and give the
// test hostnames a real (local) resolution, so nothing leaves the machine:
// a tiny DNS server answers every A query with the loopback address and the
// process resolver is pointed at it for the duration of the test.

// freeTCPPort returns a port nothing listens on.
func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// fakeSingBoxBin stands in for the sing-box binary: it accepts every check,
// so a configuration push to a test agent is accepted without a real data plane.
func fakeSingBoxBin(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "sing-box")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// failingSingBoxBin stands in for the sing-box binary that rejects every
// check, so a configuration push to the test agent is refused (the agent
// answers status, but will not serve a new configuration).
func failingSingBoxBin(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "sing-box")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// startFakeDNS answers every A query with ip from a local DNS server and
// points the process resolver at it. The real resolver is restored when the
// test ends.
func startFakeDNS(t *testing.T, ip string) {
	t.Helper()
	udpAddr, err := net.ResolveUDPAddr("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	pc, err := net.ListenUDP("udp", udpAddr)
	if err != nil {
		t.Fatal(err)
	}
	serverAddr := pc.LocalAddr().String()
	go func() {
		buf := make([]byte, 512)
		for {
			n, peer, err := pc.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if resp := dnsAnswer(buf[:n], net.ParseIP(ip)); resp != nil {
				pc.WriteToUDP(resp, peer)
			}
		}
	}()
	t.Cleanup(func() { pc.Close() })
	old := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, serverAddr)
		},
	}
	t.Cleanup(func() { net.DefaultResolver = old })
}

// dnsAnswer builds the response to a DNS query: an A record with ip for an
// A query, an empty answer for anything else.
func dnsAnswer(query []byte, ip net.IP) []byte {
	var p dnsmessage.Parser
	header, err := p.Start(query)
	if err != nil {
		return nil
	}
	question, err := p.Question()
	if err != nil {
		return nil
	}
	var msg dnsmessage.Message
	msg.ID = header.ID
	msg.Response = true
	msg.Questions = []dnsmessage.Question{question}
	if question.Type == dnsmessage.TypeA && ip.To4() != nil {
		msg.Answers = []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{
				Name:  question.Name,
				Type:  dnsmessage.TypeA,
				Class: dnsmessage.ClassINET,
				TTL:   60,
			},
			Body: &dnsmessage.AResource{A: [4]byte(ip.To4())},
		}}
	}
	packed, err := msg.Pack()
	if err != nil {
		return nil
	}
	return packed
}

// issueTestCert makes a self-signed certificate carrying the given DNS names
// and IP addresses.
func issueTestCert(t *testing.T, dnsNames []string, ips []net.IP) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		DNSNames:     dnsNames,
		IPAddresses:  ips,
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// startNodeAgent runs a real agent.Server for node n on its agent port, so
// the panel can reach it over the pinned control channel. It returns a stop
// function; the agent is also stopped when the test ends.
func startNodeAgent(t *testing.T, c *Core, n Node) (stop func()) {
	t.Helper()
	return startNodeAgentBin(t, c, n, fakeSingBoxBin(t))
}

// startNodeAgentBin is startNodeAgent with a chosen sing-box binary, so a test
// can make the agent refuse configurations.
func startNodeAgentBin(t *testing.T, c *Core, n Node, bin string) (stop func()) {
	t.Helper()
	ca, err := c.CA(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bundle := agent.Bundle{Port: n.Settings.AgentPort, CA: ca.CertPEM, Cert: n.Secret.AgentCert, Key: n.Secret.AgentKey}
	tlsCfg, err := bundle.TLSConfig()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	mgr := singbox.New(bin, dir, slog.New(slog.DiscardHandler))
	srv := agent.NewServer(mgr, dir, slog.New(slog.DiscardHandler))
	hs := &http.Server{Handler: srv.Handler(), TLSConfig: tlsCfg, ErrorLog: log.New(io.Discard, "", 0)}
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(n.Settings.AgentPort))
	if err != nil {
		t.Fatal(err)
	}
	go hs.ServeTLS(ln, "", "")
	stop = func() { hs.Close() }
	t.Cleanup(stop)
	return stop
}

// A certificate is checked against a hostname by its DNS names and against an
// address by its IP addresses; an unreadable certificate covers nothing.
func TestCertCoversHost(t *testing.T) {
	dns := issueTestCert(t, []string{"example.com", "www.example.com"}, nil)
	wild := issueTestCert(t, []string{"*.example.com"}, nil)
	v4 := issueTestCert(t, nil, []net.IP{net.ParseIP("203.0.113.7")})
	v6 := issueTestCert(t, nil, []net.IP{net.ParseIP("2001:db8::7")})

	cases := []struct {
		name string
		cert string
		host string
		want bool
	}{
		{"exact DNS name", dns, "example.com", true},
		{"DNS name is case-insensitive", dns, "EXAMPLE.COM", true},
		{"DNS name mismatch", dns, "other.com", false},
		{"wildcard covers a subdomain", wild, "sub.example.com", true},
		{"wildcard does not cover the apex", wild, "example.com", false},
		{"IPv4 match", v4, "203.0.113.7", true},
		{"IPv4 mismatch", v4, "203.0.113.8", false},
		{"IPv6 match", v6, "2001:db8::7", true},
		{"IPv6 mismatch", v6, "2001:db8::8", false},
		{"an IP certificate does not cover a hostname", v4, "example.com", false},
		{"a DNS certificate does not cover an IP", dns, "203.0.113.7", false},
		{"invalid PEM", "this is not a certificate", "example.com", false},
		{"empty PEM", "", "example.com", false},
	}
	for _, tc := range cases {
		if got := certCoversHost(tc.cert, tc.host); got != tc.want {
			t.Errorf("%s: certCoversHost(%q) = %v, want %v", tc.name, tc.host, got, tc.want)
		}
	}
}

// Moving a joined server to a new domain keeps everything that identifies it
// and re-issues every certificate that named the old one; the running agent
// stays connected without a restart or a re-join.
func TestNodeDomainRenameJoined(t *testing.T) {
	c, _ := newBindingCore(t)
	ctx := context.Background()
	startFakeDNS(t, "127.0.0.1")
	c.resolveHost = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}

	// The TLS inbound the entry point serves.
	in, err := c.CreateInbound(ctx, InboundInput{Protocol: proxy.Hysteria2, Port: 30443, Enabled: true, ServerName: "entry.example.test"})
	if err != nil {
		t.Fatal(err)
	}

	agentPort := freeTCPPort(t)
	n, err := c.CreateNode(ctx, NodeInput{
		Name: "Moved", Kind: NodeAgent, Address: "old.example.test",
		IsExit: true, IsEntry: true, Enabled: true,
		HopProtocol: proxy.Hysteria2, AgentPort: agentPort,
	})
	if err != nil {
		t.Fatal(err)
	}
	// A place set by hand must survive the move.
	if err := c.SetNodeLocation(ctx, n.ID, &Location{Lat: 10.5, Lon: 20.5}); err != nil {
		t.Fatal(err)
	}
	// The node has joined, and its entry certificate exists for the old name.
	n, err = c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	joined := time.Now()
	n.Settings.JoinedAt = &joined
	if err := c.saveNode(ctx, n); err != nil {
		t.Fatal(err)
	}
	n, err = c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	inbounds, err := c.Inbounds(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.entryInbounds(ctx, &n, inbounds); err != nil {
		t.Fatal(err)
	}
	n, err = c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	oldEntrySHA := n.Settings.EntryCerts[strconv.FormatInt(in.ID, 10)].CertSHA256
	oldHopSHA := n.Settings.Hop.CertSHA256
	oldAgentCert, oldAgentKey, oldPrevCert := n.Secret.AgentCert, n.Secret.AgentKey, n.Secret.PrevAgentCert
	oldHopPort := n.Settings.HopPort

	// The real agent, running at the node's address.
	startNodeAgent(t, c, n)

	// A client, so the links have something to render.
	cl, err := c.CreateClient(ctx, ClientInput{Name: "c1", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}

	// The move itself.
	updated, err := c.UpdateNode(ctx, n.ID, NodeInput{
		Name: "Moved", Kind: NodeAgent, Address: "new.example.test",
		IsExit: true, IsEntry: true, Enabled: true,
		HopProtocol: proxy.Hysteria2, AgentPort: agentPort,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Identity, control keys, roles and ports are untouched.
	if updated.ID != n.ID {
		t.Fatalf("ID changed: %d -> %d", n.ID, updated.ID)
	}
	if updated.Secret.AgentCert != oldAgentCert || updated.Secret.AgentKey != oldAgentKey || updated.Secret.PrevAgentCert != oldPrevCert {
		t.Fatal("the control-channel certificates were replaced")
	}
	if !updated.IsExit || !updated.IsEntry || !updated.Enabled {
		t.Fatalf("roles changed: %+v", updated)
	}
	if updated.Settings.AgentPort != agentPort || updated.Settings.HopPort != oldHopPort {
		t.Fatalf("ports changed: agent %d hop %d", updated.Settings.AgentPort, updated.Settings.HopPort)
	}
	if updated.Address != "new.example.test" {
		t.Fatalf("address is %q", updated.Address)
	}
	// The hand-set place stays.
	if updated.Settings.Location == nil || !updated.Settings.Location.Manual || updated.Settings.Location.Lat != 10.5 {
		t.Fatalf("the manual location was not kept: %+v", updated.Settings.Location)
	}

	// The Hysteria2 hop certificate is re-issued for the new name only.
	if updated.Settings.Hop.ServerName != "new.example.test" {
		t.Fatalf("hop server name is %q", updated.Settings.Hop.ServerName)
	}
	if !certCoversHost(updated.Settings.Hop.Certificate, "new.example.test") {
		t.Fatal("the hop certificate does not cover the new address")
	}
	if certCoversHost(updated.Settings.Hop.Certificate, "old.example.test") {
		t.Fatal("the hop certificate still covers the old address")
	}
	if updated.Settings.Hop.CertSHA256 == oldHopSHA || updated.Settings.Hop.CertSHA256 == "" {
		t.Fatal("the hop certificate was not re-issued")
	}

	// The entry certificate is re-issued for the new name only.
	newEntry := updated.Settings.EntryCerts[strconv.FormatInt(in.ID, 10)]
	if !certCoversHost(newEntry.Certificate, "new.example.test") {
		t.Fatal("the entry certificate does not cover the new address")
	}
	if certCoversHost(newEntry.Certificate, "old.example.test") {
		t.Fatal("the entry certificate still covers the old address")
	}
	if newEntry.CertSHA256 == "" || newEntry.CertSHA256 == oldEntrySHA {
		t.Fatal("the entry certificate was not re-issued")
	}

	// The agent never restarted or re-joined: the swapped client answers.
	c.nodeMu.Lock()
	swapped := c.nodeClients[n.ID]
	c.nodeMu.Unlock()
	if swapped == nil {
		t.Fatal("the node has no client after the move")
	}
	if _, err := swapped.Status(ctx); err != nil {
		t.Fatalf("the agent did not answer after the move: %v", err)
	}

	// The client links point at the new address with the new certificate.
	links, err := c.ClientLinks(ctx, cl)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, l := range links {
		if l.Host == "old.example.test" {
			t.Fatal("a client link still points at the old address")
		}
		if l.Host == "new.example.test" {
			found = true
			if l.Inbound.Settings.CertSHA256 != newEntry.CertSHA256 {
				t.Fatalf("the client link pins %q, want %q", l.Inbound.Settings.CertSHA256, newEntry.CertSHA256)
			}
		}
	}
	if !found {
		t.Fatal("no client link at the new address")
	}

	// A chain through the node dials it at the new address.
	ch, err := c.CreateChain(ctx, ChainInput{Name: "ViaMoved", Edges: []EdgeInput{{From: 0, To: n.ID}}})
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	var edgeID int64
	for _, e := range ch.Edges {
		if e.ToNodeID == n.ID {
			edgeID = e.ID
		}
	}
	_, outbounds, _, err := c.chainRouting(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	foundOut := false
	for _, ob := range outbounds {
		if ob["tag"] == proxy.ClinkTag(edgeID) {
			foundOut = true
			if ob["server"] != "new.example.test" {
				t.Fatalf("the chain outbound dials %v, want new.example.test", ob["server"])
			}
		}
	}
	if !foundOut {
		t.Fatal("no chain outbound to the moved node")
	}

	// A place looked up from the old address is stale once the address moves,
	// while a hand-set pin is kept: a second, unjoined node with an automatic
	// place loses it.
	auto, err := c.CreateNode(ctx, NodeInput{Name: "Auto", Kind: NodeAgent, Address: "auto.example.test", IsExit: true, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	autoNode, err := c.Node(ctx, auto.ID)
	if err != nil {
		t.Fatal(err)
	}
	autoNode.Settings.Location = &Location{Lat: 1, Lon: 2} // not manual
	if err := c.saveNode(ctx, autoNode); err != nil {
		t.Fatal(err)
	}
	c.geoMu.Lock()
	c.geoTried[auto.ID] = time.Now()
	c.geoMu.Unlock()
	movedAuto, err := c.UpdateNode(ctx, auto.ID, NodeInput{Name: "Auto", Kind: NodeAgent, Address: "auto2.example.test", IsExit: true, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if movedAuto.Settings.Location != nil {
		t.Fatalf("the automatic location was kept: %+v", movedAuto.Settings.Location)
	}
	c.geoMu.Lock()
	_, stillTried := c.geoTried[auto.ID]
	c.geoMu.Unlock()
	if stillTried {
		t.Fatal("the lookup memory of the moved node was not cleared")
	}
}

// An update that leaves the address out — the enable/disable toggle — keeps
// the address that is there.
func TestNodeDomainEmptyAddressKept(t *testing.T) {
	c, _ := newBindingCore(t)
	ctx := context.Background()
	n, err := c.CreateNode(ctx, NodeInput{Name: "A", Kind: NodeAgent, Address: "old.example.test", IsExit: true, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.UpdateNode(ctx, n.ID, NodeInput{Name: "A", Kind: NodeAgent, Address: "   ", IsExit: true, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Address != "old.example.test" {
		t.Fatalf("address changed to %q", got.Address)
	}
}

// A trailing dot is not part of the address: it is trimmed on the way in.
func TestNodeDomainTrailingDot(t *testing.T) {
	c, _ := newBindingCore(t)
	ctx := context.Background()
	c.resolveHost = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}
	n, err := c.CreateNode(ctx, NodeInput{Name: "A", Kind: NodeAgent, Address: "old.example.test", IsExit: true, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.UpdateNode(ctx, n.ID, NodeInput{Name: "A", Kind: NodeAgent, Address: "New.Example.Test.", IsExit: true, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Address != "new.example.test" {
		t.Fatalf("address is %q, want the normalized new.example.test", got.Address)
	}
	// And it is stored without the dot.
	again, err := c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Address != "new.example.test" {
		t.Fatalf("stored address is %q", again.Address)
	}
}

// A hostname that is not a hostname is refused, and the stored address stands.
func TestNodeDomainInvalidHostname(t *testing.T) {
	c, _ := newBindingCore(t)
	ctx := context.Background()
	n, err := c.CreateNode(ctx, NodeInput{Name: "A", Kind: NodeAgent, Address: "old.example.test", IsExit: true, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.UpdateNode(ctx, n.ID, NodeInput{Name: "A", Kind: NodeAgent, Address: "not a hostname!", IsExit: true, Enabled: true})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "address" || ve.Code != "invalid_hostname" {
		t.Fatalf("got %v, want address/invalid_hostname", err)
	}
	got, err := c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Address != "old.example.test" {
		t.Fatalf("address changed to %q", got.Address)
	}
}

// An address another server already holds is refused, and the stored address
// stands.
func TestNodeDomainDuplicateAddress(t *testing.T) {
	c, _ := newBindingCore(t)
	ctx := context.Background()
	a, err := c.CreateNode(ctx, NodeInput{Name: "A", Kind: NodeAgent, Address: "a.example.test", IsExit: true, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateNode(ctx, NodeInput{Name: "B", Kind: NodeAgent, Address: "b.example.test", IsExit: true, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	_, err = c.UpdateNode(ctx, a.ID, NodeInput{Name: "A", Kind: NodeAgent, Address: "b.example.test", IsExit: true, Enabled: true})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "address" || ve.Code != "address_taken" {
		t.Fatalf("got %v, want address/address_taken", err)
	}
	got, err := c.Node(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Address != "a.example.test" {
		t.Fatalf("address changed to %q", got.Address)
	}
}

// A domain that does not resolve is refused before anything changes: the
// stored address and the running client stay.
func TestNodeDomainUnresolvable(t *testing.T) {
	c, _ := newBindingCore(t)
	ctx := context.Background()
	c.resolveHost = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		return nil, errors.New("no such host")
	}
	n, err := c.CreateNode(ctx, NodeInput{Name: "A", Kind: NodeAgent, Address: "old.example.test", IsExit: true, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	n, err = c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	joined := time.Now()
	n.Settings.JoinedAt = &joined
	if err := c.saveNode(ctx, n); err != nil {
		t.Fatal(err)
	}
	// An existing client of the node.
	n, err = c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.nodeClient(ctx, n); err != nil {
		t.Fatal(err)
	}
	_, err = c.UpdateNode(ctx, n.ID, NodeInput{Name: "A", Kind: NodeAgent, Address: "new.example.test", IsExit: true, Enabled: true})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "address" || ve.Code != "address_resolve_failed" {
		t.Fatalf("got %v, want address/address_resolve_failed", err)
	}
	got, err := c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Address != "old.example.test" {
		t.Fatalf("address changed to %q", got.Address)
	}
	c.nodeMu.Lock()
	_, hasClient := c.nodeClients[n.ID]
	c.nodeMu.Unlock()
	if !hasClient {
		t.Fatal("the existing client was dropped")
	}
}

// A domain that resolves but does not lead to the node — nothing listening,
// or a certificate that is not the node's — is refused, and the stored
// address and the running client stay.
func TestNodeDomainUnreachable(t *testing.T) {
	c, _ := newBindingCore(t)
	ctx := context.Background()
	startFakeDNS(t, "127.0.0.1")
	c.resolveHost = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}
	agentPort := freeTCPPort(t)
	n, err := c.CreateNode(ctx, NodeInput{Name: "A", Kind: NodeAgent, Address: "old.example.test", IsExit: true, Enabled: true, AgentPort: agentPort})
	if err != nil {
		t.Fatal(err)
	}
	n, err = c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	joined := time.Now()
	n.Settings.JoinedAt = &joined
	if err := c.saveNode(ctx, n); err != nil {
		t.Fatal(err)
	}
	// The agent runs and the panel connects to it.
	stop := startNodeAgent(t, c, n)
	n, err = c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	cl, err := c.nodeClient(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Status(ctx); err != nil {
		t.Fatal(err)
	}
	// The agent goes away: the new address resolves but nothing answers it.
	stop()
	_, err = c.UpdateNode(ctx, n.ID, NodeInput{Name: "A", Kind: NodeAgent, Address: "new.example.test", IsExit: true, Enabled: true, AgentPort: agentPort})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "address" || ve.Code != "address_unreachable" {
		t.Fatalf("got %v, want address/address_unreachable", err)
	}
	got, err := c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Address != "old.example.test" {
		t.Fatalf("address changed to %q", got.Address)
	}
	c.nodeMu.Lock()
	kept := c.nodeClients[n.ID]
	c.nodeMu.Unlock()
	if kept == nil {
		t.Fatal("the existing client was dropped")
	}
}

// A move whose new configuration the node refuses is rolled back whole: the
// old address stands and the entry certificates are the old ones, not the
// freshly issued ones the failed move left in memory.
func TestNodeDomainRollbackKeepsOldCerts(t *testing.T) {
	c, _ := newBindingCore(t)
	ctx := context.Background()
	startFakeDNS(t, "127.0.0.1")
	c.resolveHost = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}

	in, err := c.CreateInbound(ctx, InboundInput{Protocol: proxy.Hysteria2, Port: 30443, Enabled: true, ServerName: "entry.example.test"})
	if err != nil {
		t.Fatal(err)
	}

	agentPort := freeTCPPort(t)
	n, err := c.CreateNode(ctx, NodeInput{
		Name: "Roll", Kind: NodeAgent, Address: "old.example.test",
		IsExit: true, IsEntry: true, Enabled: true,
		HopProtocol: proxy.Hysteria2, AgentPort: agentPort,
	})
	if err != nil {
		t.Fatal(err)
	}
	n, err = c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	joined := time.Now()
	n.Settings.JoinedAt = &joined
	if err := c.saveNode(ctx, n); err != nil {
		t.Fatal(err)
	}
	n, err = c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	inbounds, err := c.Inbounds(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.entryInbounds(ctx, &n, inbounds); err != nil {
		t.Fatal(err)
	}
	n, err = c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	key := strconv.FormatInt(in.ID, 10)
	oldEntry := n.Settings.EntryCerts[key]
	if oldEntry.CertSHA256 == "" {
		t.Fatal("no entry certificate was issued for the old address")
	}

	// The agent answers status, but its sing-box rejects every configuration.
	startNodeAgentBin(t, c, n, failingSingBoxBin(t))

	// The move is refused when the node will not serve the new configuration.
	_, err = c.UpdateNode(ctx, n.ID, NodeInput{
		Name: "Roll", Kind: NodeAgent, Address: "new.example.test",
		IsExit: true, IsEntry: true, Enabled: true,
		HopProtocol: proxy.Hysteria2, AgentPort: agentPort,
	})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "address" || ve.Code != "address_probe_failed" {
		t.Fatalf("got %v, want address/address_probe_failed", err)
	}

	// The old address stands and the entry certificate is the old one.
	got, err := c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Address != "old.example.test" {
		t.Fatalf("address is %q, want the old one", got.Address)
	}
	if entry := got.Settings.EntryCerts[key]; entry.CertSHA256 != oldEntry.CertSHA256 || entry.Certificate != oldEntry.Certificate {
		t.Fatal("the entry certificate was not rolled back to the old one")
	}
}

// An imported link keeps the address it was imported with, whatever the
// update asks for.
func TestNodeDomainLinkAddressKept(t *testing.T) {
	c, _ := newBindingCore(t)
	ctx := context.Background()
	n, err := c.CreateNode(ctx, NodeInput{Kind: NodeLink, Enabled: true, Link: "trojan://secret@imported.example.com:443#L"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.UpdateNode(ctx, n.ID, NodeInput{Name: "L", Kind: NodeLink, Address: "attempted.example.com", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Address != "imported.example.com" {
		t.Fatalf("the link address changed to %q", got.Address)
	}
	again, err := c.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Address != "imported.example.com" {
		t.Fatalf("the stored link address changed to %q", again.Address)
	}
}
