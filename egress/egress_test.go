package egress

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestPublicRejectsInternalAddresses(t *testing.T) {
	for _, addr := range []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.100.100.200",
		"0.0.0.0", "::1", "::", "fe80::1", "fd00:ec2::254", "::ffff:127.0.0.1", "64:ff9b::a9fe:a9fe", "224.0.0.1",
	} {
		if Public(netip.MustParseAddr(addr)) {
			t.Errorf("%s should not be public", addr)
		}
	}
	for _, addr := range []string{"1.1.1.1", "93.184.216.34", "2606:4700:4700::1111"} {
		if !Public(netip.MustParseAddr(addr)) {
			t.Errorf("%s should be public", addr)
		}
	}
}

func TestClientRefusesPrivateNetworksUnlessAllowed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	localhost := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)

	for _, url := range []string{srv.URL, localhost} {
		_, err := Client(time.Second, false).Get(url)
		if err == nil || !strings.Contains(err.Error(), "not allowed") {
			t.Errorf("GET %s: want a refusal, got %v", url, err)
		}
	}

	res, err := Client(time.Second, true).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
}
