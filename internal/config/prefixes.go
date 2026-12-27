package config

import (
	"fmt"
	"net/netip"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Prefixes is a list of CIDR ranges.
type Prefixes []netip.Prefix

// UnmarshalYAML implements yaml.Unmarshaler. It reports every bad entry as a
// yaml.TypeError so the decoder carries on with the rest of the file.
func (p *Prefixes) UnmarshalYAML(node *yaml.Node) error {
	var raw []string
	if err := node.Decode(&raw); err != nil {
		return err
	}
	prefixes, errs := parsePrefixes(raw)
	if len(errs) > 0 {
		typeErr := &yaml.TypeError{}
		for _, err := range errs {
			typeErr.Errors = append(typeErr.Errors, fmt.Sprintf("line %d: %v", node.Line, err))
		}
		return typeErr
	}
	*p = prefixes
	return nil
}

func parsePrefixes(raw []string) (Prefixes, []error) {
	var (
		prefixes Prefixes
		errs     []error
	)
	for _, s := range raw {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(s))
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("invalid CIDR %q (example: 10.0.0.0/8)", s))
		case prefix.Addr().Is4In6():
			// Client IPs are normalized to plain IPv4, so this would never match.
			errs = append(errs, fmt.Errorf("CIDR %q: write IPv4 ranges in IPv4 form", s))
		default:
			prefixes = append(prefixes, prefix.Masked())
		}
	}
	return prefixes, errs
}
