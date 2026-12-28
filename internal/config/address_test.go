package config

import (
	"reflect"
	"testing"
)

func TestAddresses(t *testing.T) {
	external := func(env map[string]string) Service {
		return Service{Name: "s", Kind: ServiceKindExternal, Env: env}
	}
	tests := []struct {
		name string
		svc  Service
		want []Address
	}{
		{name: "a container's name for this machine is localhost here",
			svc:  external(map[string]string{"U": "http://host.docker.internal:9090"}),
			want: []Address{{URL: "http://localhost:9090", Host: "localhost", Port: 9090}}},
		{name: "a scheme's own port",
			svc:  external(map[string]string{"A": "http://a.test", "B": "https://b.test"}),
			want: []Address{{URL: "http://a.test", Host: "a.test", Port: 80}, {URL: "https://b.test", Host: "b.test", Port: 443}}},
		{name: "credentials, path and query are left out",
			svc:  external(map[string]string{"U": "postgres://me:hunter2@db.test:5432/app?token=abc#x"}),
			want: []Address{{URL: "postgres://db.test:5432", Host: "db.test", Port: 5432}}},
		{name: "an IPv6 host",
			svc:  external(map[string]string{"U": "http://[::1]:8080/x"}),
			want: []Address{{URL: "http://[::1]:8080", Host: "::1", Port: 8080}}},
		{name: "values that are no address",
			svc: external(map[string]string{"A": "gpt-5", "B": "", "C": "redis://cache.test", "D": "http://", "E": "http://x.test:99999", "F": "sk:1234"})},
		{name: "two variables with one address",
			svc:  external(map[string]string{"A": "http://a.test/v1", "B": "http://a.test/v2"}),
			want: []Address{{URL: "http://a.test", Host: "a.test", Port: 80}}},
		{name: "variants in the list's order",
			svc: Service{Name: "s", Kind: ServiceKindExternal, VariantOrder: []string{"real", "mock"}, Variants: map[string]Variant{
				"mock": {Env: map[string]string{"U": "http://m.test"}},
				"real": {Env: map[string]string{"U": "https://r.test"}, Secrets: []string{"KEY"}},
			}},
			want: []Address{{Variant: "real", URL: "https://r.test", Host: "r.test", Port: 443}, {Variant: "mock", URL: "http://m.test", Host: "m.test", Port: 80}}},
		{name: "a service Redpact starts", svc: Service{Name: "s", Kind: ServiceKindInline, Env: map[string]string{"U": "http://a.test"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Addresses(tt.svc); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Addresses = %+v, want %+v", got, tt.want)
			}
		})
	}
}
