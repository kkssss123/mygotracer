package summary

import "testing"

func TestNormalizeIP(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "ipv4 with port", input: "127.0.0.1:5000", want: "127.0.0.1"},
		{name: "ipv4 without port", input: " 203.0.113.10 ", want: "203.0.113.10"},
		{name: "ipv4-mapped ipv6 with port", input: "[::ffff:127.0.0.1]:8080", want: "127.0.0.1"},
		{name: "ipv4-mapped ipv6 without port", input: "::ffff:127.0.0.1", want: "127.0.0.1"},
		{name: "ipv6 with port", input: "[2001:db8::1]:443", want: "2001:db8::1"},
		{name: "ipv6 without port", input: "2001:db8::1", want: "2001:db8::1"},
		{name: "comma chain rejected", input: "203.0.113.1, 10.0.0.1", want: ""},
		{name: "empty port rejected", input: "127.0.0.1:", want: ""},
		{name: "zone id rejected", input: "fe80::1%lo0", want: ""},
		{name: "empty rejected", input: "   ", want: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeIP(tc.input); got != tc.want {
				t.Errorf("NormalizeIP(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestClientHasher(t *testing.T) {
	h := NewClientHasher("test-salt")
	id1 := h.Hash(NormalizeIP("127.0.0.1:5000"))
	id2 := h.Hash(NormalizeIP("[::ffff:127.0.0.1]:9000"))
	if len(id1) != 64 || id1 != id2 {
		t.Fatalf("unexpected hash result: id1=%q id2=%q", id1, id2)
	}
}

func TestParseOperatorIPs(t *testing.T) {
	h := NewClientHasher("test-salt")

	empty, err := ParseOperatorIPs("  ", h)
	if err != nil || empty != nil {
		t.Fatalf("empty operator IPs = (%v, %v), want (nil, nil)", empty, err)
	}

	ops, err := ParseOperatorIPs("127.0.0.1, [::ffff:10.0.0.1]:8080", h)
	if err != nil {
		t.Fatalf("ParseOperatorIPs failed: %v", err)
	}
	if _, ok := ops[h.Hash("127.0.0.1")]; !ok {
		t.Errorf("expected 127.0.0.1 hash in operator map")
	}
	if _, ok := ops[h.Hash("10.0.0.1")]; !ok {
		t.Errorf("expected 10.0.0.1 hash in operator map")
	}

	if _, err := ParseOperatorIPs("127.0.0.1, not-an-ip", h); err == nil {
		t.Errorf("expected error for invalid operator IP")
	}
}
