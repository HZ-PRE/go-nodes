package utils

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"time"

	"github.com/go-acme/lego/v4/challenge/dns01"
)

func propagationPreCheck(nameservers []string) dns01.WrapPreCheckFunc {
	return func(domain, fqdn, value string, authoritative dns01.PreCheckFunc) (bool, error) {
		err := checkRecursiveTXT(fqdn, value, nameservers, 10*time.Second)
		if err == nil {
			return true, nil
		}
		// A cached negative answer may outlive the newly published TXT record.
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			ok, authErr := authoritative(fqdn, value)
			if ok && authErr == nil {
				log.Printf("[%s] DNS-01: authoritative servers confirmed TXT %s after recursive lookup missed it", domain, fqdn)
				return true, nil
			}
			if authErr != nil {
				err = errors.Join(err, fmt.Errorf("authoritative check: %w", authErr))
			}
		}
		log.Printf("[%s] DNS-01 precheck failed: %v", domain, err)
		return false, err
	}
}

// checkRecursiveTXT requires the current challenge value at every resolver.
// Go's resolver sends RD=1 and handles TXT chunks and truncated UDP responses.
func checkRecursiveTXT(fqdn, value string, nameservers []string, timeout time.Duration) error {
	if len(nameservers) == 0 {
		return fmt.Errorf("DNS-01: no recursive nameservers configured")
	}
	var failures []error
	for _, nameserver := range nameservers {
		resolver := &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, nameserver)
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		records, err := resolver.LookupTXT(ctx, fqdn)
		cancel()
		if err != nil {
			failures = append(failures, fmt.Errorf("resolver %s TXT %s: %w", nameserver, fqdn, err))
			continue
		}
		found := false
		for _, record := range records {
			if record == value {
				found = true
				break
			}
		}
		if !found {
			failures = append(failures, fmt.Errorf("resolver %s TXT %s: expected challenge value missing (%d TXT records)", nameserver, fqdn, len(records)))
		}
	}
	return errors.Join(failures...)
}
