package provider

import "testing"

func TestParsePortRange(t *testing.T) {
	cases := []struct {
		raw   string
		first int
		last  int
		ok    bool
	}{
		{raw: "50000-60000", first: 50000, last: 60000, ok: true},
		{raw: "(50000,60000)", first: 50000, last: 60000, ok: true},
		{raw: "50000, 60000", first: 50000, last: 60000, ok: true},
		{raw: "20000", first: 20000, last: 20000, ok: true},
		{raw: "(20000)", first: 20000, last: 20000, ok: true},
		{raw: "", ok: false},
		{raw: "abc", ok: false},
		{raw: "60000-50000", ok: false},
		{raw: "0-100", ok: false},
	}
	for _, item := range cases {
		first, last, ok := ParsePortRange(item.raw)
		if ok != item.ok || first != item.first || last != item.last {
			t.Fatalf("ParsePortRange(%q) = (%d, %d, %v), want (%d, %d, %v)",
				item.raw, first, last, ok, item.first, item.last, item.ok)
		}
	}
}
