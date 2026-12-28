package config

import (
	"net"
	"net/url"
	"slices"
	"strconv"
)

// Address is one place an external service is reached at.
type Address struct {
	// Variant is the variant that gives it, empty for the service's own env.
	Variant string
	// URL is the scheme, host and port alone.
	URL  string
	Host string
	Port int
}

// Addresses returns where an external service is, as its list says: the
// values of its env and its variants' env that are URLs with a known port.
// An address a variant keeps in a secret is not among them.
func Addresses(svc Service) []Address {
	if svc.Kind != ServiceKindExternal {
		return nil
	}
	var out []Address
	add := func(variant string, env map[string]string) {
		for _, name := range sortedKeys(env) {
			a, ok := parseAddress(env[name])
			a.Variant = variant
			if ok && !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	add("", svc.Env)
	for _, v := range svc.VariantOrder {
		add(v, svc.Variants[v].Env)
	}
	return out
}

// parseAddress reads value as a URL and keeps only where it leads: its
// credentials, path and query may hold a secret.
func parseAddress(value string) (Address, bool) {
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" {
		return Address{}, false
	}
	port := map[string]int{"http": 80, "https": 443}[u.Scheme]
	given := u.Port()
	if given != "" {
		port, _ = strconv.Atoi(given)
	}
	if port < 1 || port > 65535 {
		return Address{}, false
	}
	host := u.Hostname()
	// A container's name for this machine, which need not resolve on it.
	if host == "host.docker.internal" {
		host = "localhost"
		u.Host = host
		if given != "" {
			u.Host = net.JoinHostPort(host, given)
		}
	}
	return Address{URL: (&url.URL{Scheme: u.Scheme, Host: u.Host}).String(), Host: host, Port: port}, true
}
