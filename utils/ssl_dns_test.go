package utils

import (
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func startChallengeDNS(t *testing.T, rcode int, records ...[]string) (string, *atomic.Int32) {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	queries := &atomic.Int32{}
	started := make(chan struct{})
	server := &dns.Server{
		PacketConn:        conn,
		NotifyStartedFunc: func() { close(started) },
		Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
			queries.Add(1)
			response := new(dns.Msg)
			response.SetReply(r)
			response.RecursionAvailable = true
			response.Rcode = rcode
			// Model a resolver without a cached answer: RD=0 must not pass.
			if !r.RecursionDesired {
				response.Rcode = dns.RcodeRefused
			} else if rcode == dns.RcodeSuccess {
				for _, chunks := range records {
					response.Answer = append(response.Answer, &dns.TXT{
						Hdr: dns.RR_Header{Name: r.Question[0].Name, Rrtype: dns.TypeTXT, Class: dns.ClassINET, Ttl: 120},
						Txt: chunks,
					})
				}
			}
			if err := w.WriteMsg(response); err != nil {
				t.Errorf("DNS response: %v", err)
			}
		}),
	}
	done := make(chan error, 1)
	go func() { done <- server.ActivateAndServe() }()
	select {
	case <-started:
	case err := <-done:
		conn.Close()
		t.Fatalf("start DNS server: %v", err)
	}
	t.Cleanup(func() {
		if err := server.Shutdown(); err != nil {
			t.Error(err)
		}
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return conn.LocalAddr().String(), queries
}

func TestRecursiveTXTRequiresRecursionAndAllResolvers(t *testing.T) {
	first, firstQueries := startChallengeDNS(t, dns.RcodeSuccess, []string{"stale"}, []string{"current-", "challenge"})
	second, secondQueries := startChallengeDNS(t, dns.RcodeSuccess, []string{"current-challenge"})
	err := checkRecursiveTXT("_acme-challenge.example.com.", "current-challenge", []string{first, second}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if firstQueries.Load() == 0 || secondQueries.Load() == 0 {
		t.Fatal("every resolver must be queried")
	}
}

func TestRecursiveTXTRejectsMissingOrStaleRecord(t *testing.T) {
	for _, test := range []struct {
		name    string
		rcode   int
		records [][]string
	}{
		{name: "NXDOMAIN", rcode: dns.RcodeNameError},
		{name: "empty", rcode: dns.RcodeSuccess},
		{name: "stale", rcode: dns.RcodeSuccess, records: [][]string{{"previous-challenge"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			first, _ := startChallengeDNS(t, dns.RcodeSuccess, []string{"current-challenge"})
			second, _ := startChallengeDNS(t, test.rcode, test.records...)
			err := checkRecursiveTXT("_acme-challenge.example.com.", "current-challenge", []string{first, second}, time.Second)
			if err == nil || !strings.Contains(err.Error(), second) {
				t.Fatalf("expected error identifying failing resolver %s, got %v", second, err)
			}
		})
	}
}

func TestRecursiveTXTRejectsNoResolvers(t *testing.T) {
	if err := checkRecursiveTXT("_acme-challenge.example.com.", "current-challenge", nil, time.Second); err == nil {
		t.Fatal("empty resolver list must not pass")
	}
}

func TestPropagationPreCheckRechecksNegativeAnswer(t *testing.T) {
	resolver, _ := startChallengeDNS(t, dns.RcodeNameError)
	check := propagationPreCheck([]string{resolver})
	const fqdn, value = "_acme-challenge.example.com.", "current-challenge"
	for _, published := range []bool{true, false} {
		authErr := errors.New("TXT not yet published")
		ok, err := check("example.com", fqdn, value, func(name, expected string) (bool, error) {
			if name != fqdn || expected != value {
				t.Fatalf("unexpected authoritative check: %q %q", name, expected)
			}
			if published {
				return true, nil
			}
			return false, authErr
		})
		if ok != published || (published && err != nil) || (!published && !errors.Is(err, authErr)) {
			t.Fatalf("published=%v: got (%v, %v)", published, ok, err)
		}
	}
}
