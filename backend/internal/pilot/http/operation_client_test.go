package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

// The legacy upstream fixtures in this package use httptest on loopback.
func TestMain(m *testing.M) {
	if err := os.Setenv("SUBPILOT_OPERATIONS_HOSTS", "127.0.0.1,::1"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func TestOperationAddresses(t *testing.T) {
	t.Setenv("SUBPILOT_OPERATIONS_HOSTS", " Local.Example ,internal")
	for _, c := range []struct {
		ip, host string
		allow    bool
	}{
		{"8.8.8.8", "public", true},
		{"127.0.0.1", "localhost", false},
		{"::1", "internal", true},
		{"::ffff:127.0.0.1", "public", false},
		{"10.0.0.4", "sub.local.example", false},
		{"10.0.0.4", "local.example", true},
		{"100.100.100.200", "internal", false},
		{"169.254.169.254", "internal", false},
		{"64:ff9b::7f00:1", "internal", false},
		{"fe80::1", "internal", false},
		{"fc00::1", "public", false},
		{"224.0.0.1", "internal", false},
	} {
		if operationAddressAllowed(netip.MustParseAddr(c.ip), c.host) != c.allow {
			t.Errorf("unexpected access to %s via %s", c.ip, c.host)
		}
	}
}

func TestPublicBalanceHTTPURL(t *testing.T) {
	// This validation must never resolve names or inherit private-host exceptions.
	t.Setenv("SUBPILOT_OPERATIONS_HOSTS", "127.0.0.1,10.0.0.1,::1,example.org")
	for _, raw := range []string{
		"http://8.8.8.8", "http://8.8.8.8:8080/api", "http://1.1.1.1:65535/",
		"http://[2606:4700:4700::1111]", "http://[2606:4700:4700::1111]:80/path",
	} {
		if !PublicBalanceHTTPURL(raw) {
			t.Errorf("public IP rejected %q", raw)
		}
	}
	for _, raw := range []string{
		"", "https://8.8.8.8", "//8.8.8.8", "http:8.8.8.8", "http://example.org:80",
		"http://127.0.0.1", "http://10.0.0.1", "http://[::1]", "http://[::ffff:10.0.0.1]",
		"http://169.254.169.254", "http://100.100.100.200", "http://192.0.2.3:8000", "http://[fd00::1]",
		"http://[64:ff9b::7f00:1]", "http://[2606:4700:4700::1111%25eth0]", "http://[8.8.8.8]",
		"http://8.8.8.8:", "http://8.8.8.8:0", "http://8.8.8.8:65536", "http://8.8.8.8:+80",
		"http://user:pw@8.8.8.8", "http://@8.8.8.8", "http://8.8.8.8?", "http://8.8.8.8/?k=v",
		"http://8.8.8.8/#", "http://8.8.8.8#fragment", "http://8.8.8.8/%0a", "http://8.8.8.8/%5c",
	} {
		if PublicBalanceHTTPURL(raw) {
			t.Errorf("unsafe balance URL accepted %q", raw)
		}
	}
}

func TestOperationsBlockRedirectAndUnapprovedLoopback(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
		}
	}))
	defer s.Close()
	client := operationClient(time.Second)
	resp, err := client.Get(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusTemporaryRedirect || calls.Load() != 1 {
		t.Fatal("client followed redirect")
	}
	t.Setenv("SUBPILOT_OPERATIONS_HOSTS", "")
	if resp, err = client.Get(s.URL); err == nil {
		_ = resp.Body.Close()
		t.Fatal("unapproved loopback was reachable")
	}
	if calls.Load() != 1 {
		t.Fatal("private server received an unapproved request")
	}
}
