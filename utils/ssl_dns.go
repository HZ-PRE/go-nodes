package utils

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"
)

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
