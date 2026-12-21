package tunnels

import (
	"reflect"
	"testing"
)

func TestPingCommand(t *testing.T) {
	cases := []struct {
		name string
		goos string
		host string
		want string
		args []string
	}{
		{"windows ipv4", "windows", "127.0.0.1", "ping", []string{"-n", "1", "-w", "1500", "127.0.0.1"}},
		{"windows ipv6", "windows", "::1", "ping", []string{"-n", "1", "-w", "1500", "-6", "::1"}},
		{"darwin ipv4", "darwin", "example.com", "ping", []string{"-c", "1", "-W", "1500", "example.com"}},
		{"darwin ipv6", "darwin", "::1", "ping6", []string{"-c", "1", "-W", "1500", "::1"}},
		{"linux ipv4", "linux", "example.com", "ping", []string{"-c", "1", "-W", "2", "example.com"}},
		{"linux ipv6", "linux", "::1", "ping", []string{"-6", "-c", "1", "-W", "2", "::1"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			command, args := pingCommand(test.goos, test.host)
			if command != test.want || !reflect.DeepEqual(args, test.args) {
				t.Fatalf("pingCommand(%q, %q) = %s %v, want %s %v",
					test.goos, test.host, command, args, test.want, test.args)
			}
		})
	}
}

func TestParsePingLatency(t *testing.T) {
	cases := []struct {
		name   string
		output string
		want   int
		ok     bool
	}{
		{"english", "Reply from 127.0.0.1: bytes=32 time=23ms TTL=128", 23, true},
		{"english less than", "Reply from 127.0.0.1: bytes=32 time<1ms TTL=128", 1, true},
		{"chinese", "来自 127.0.0.1 的回复: 字节=32 时间=18ms TTL=128", 18, true},
		{"chinese less than", "来自 127.0.0.1 的回复: 字节=32 时间<1ms TTL=128", 1, true},
		{"linux", "64 bytes from 127.0.0.1: icmp_seq=1 ttl=64 time=0.057 ms", 0, true},
		{"missing", "Request timed out.", 0, false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, ok := parsePingLatency(test.output)
			if got != test.want || ok != test.ok {
				t.Fatalf("parsePingLatency = (%d, %v), want (%d, %v)", got, ok, test.want, test.ok)
			}
		})
	}
}
