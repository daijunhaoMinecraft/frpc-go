package provider

import "testing"

func TestIsManagedTunnelName(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"frp0123456789ab", true},
		{"frp6a000776b6c0", true},
		{"tun-0123456789ab", true},
		{"frp0123456789AB", false},
		{"frp123", false},
		{"Office RDP", false},
		{"fp0123456789ab", false},
		{"frpzzzzzzzzzzzz", false},
		{"", false},
	}
	for _, item := range cases {
		if got := IsManagedTunnelName(item.name); got != item.want {
			t.Fatalf("IsManagedTunnelName(%q) = %v, want %v", item.name, got, item.want)
		}
	}
}
