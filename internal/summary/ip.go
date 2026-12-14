package summary

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"net"
	"net/netip"
	"strings"
)

func NormalizeIP(remote string) string {
	remote = strings.TrimSpace(remote)
	if remote == "" || strings.Contains(remote, ",") {
		return ""
	}

	host := remote
	if h, p, err := net.SplitHostPort(remote); err == nil {
		if h == "" || p == "" {
			return ""
		}
		host = h
	}

	addr, err := netip.ParseAddr(host)
	if err != nil {
		return ""
	}

	addr = addr.Unmap()
	if addr.Zone() != "" {
		return ""
	}

	return addr.String()
}

type ClientHasher struct {
	mac hash.Hash
	buf [sha256.Size]byte
}

func NewClientHasher(salt string) *ClientHasher {
	return &ClientHasher{
		mac: hmac.New(sha256.New, []byte(salt)),
	}
}

func (h *ClientHasher) Hash(normalizedIP string) string {
	h.mac.Reset()
	h.mac.Write([]byte(normalizedIP))
	sum := h.mac.Sum(h.buf[:0])
	return hex.EncodeToString(sum)
}

func ParseOperatorIPs(raw string, hasher *ClientHasher) (map[string]struct{}, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}

	ipMap := make(map[string]struct{})
	for ip := range strings.SplitSeq(raw, ",") {
		norm := NormalizeIP(ip)
		if norm == "" {
			return nil, fmt.Errorf("invalid operator IP; check MYGOTRACER_OPERATOR_IPS")
		}
		ipMap[hasher.Hash(norm)] = struct{}{}
	}
	return ipMap, nil
}
