package guard

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestBlockedRanges(t *testing.T) {
	blocked := []string{"127.0.0.1", "10.1.2.3", "192.168.1.10", "172.16.0.1", "169.254.169.254", "100.100.1.1", "0.0.0.0", "224.0.0.1",
		"255.255.255.255", "::1", "::", "fe80::1", "fc00::1", "fd12::1", "ff02::1", "::ffff:127.0.0.1", "::ffff:192.168.1.1",
		"64:ff9b::7f00:1", "2002:c0a8:101::1", "2001::1", "::127.0.0.1"}
	for _, a := range blocked {
		if !Blocked(netip.MustParseAddr(a)) {
			t.Errorf("%s was allowed", a)
		}
	}
	for _, a := range []string{"1.1.1.1", "93.184.215.14", "2606:4700:4700::1111", "::ffff:8.8.8.8"} {
		if Blocked(netip.MustParseAddr(a)) {
			t.Errorf("%s was blocked", a)
		}
	}
}

// client goes through the proxy exactly as the server's own fetches do.
func client(t *testing.T, g *Guard) *http.Client {
	p, err := Start(g)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	transport := &http.Transport{Proxy: http.ProxyURL(p.URL), DisableKeepAlives: true}
	return &http.Client{Transport: transport}
}

func fetch(c *http.Client, address string) (string, error) {
	response, err := c.Get(address)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.Header.Get(BlockedHeader) != "" {
		return "", ErrBlocked
	}
	return string(body), nil
}

func refused(t *testing.T, c *http.Client, address string) {
	t.Helper()
	body, err := fetch(c, address)
	if err == nil || !strings.Contains(err.Error(), Refused) {
		t.Errorf("%s: want refusal, got body %q err %v", address, body, err)
	}
}

func TestProxyRefusesPrivateAddressesNamesAndRedirects(t *testing.T) {
	private := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "secret") }))
	defer private.Close()
	privateTLS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "secret") }))
	defer privateTLS.Close()
	allowed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, r.URL.Query().Get("to"), http.StatusFound)
	}))
	defer allowed.Close()

	lookups := 0
	g := New(AllowForTest(strings.TrimPrefix(allowed.URL, "http://")), ResolverForTest(func(_ context.Context, host string) ([]netip.Addr, error) {
		lookups++
		if host == "mixed.example" {
			return []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("10.0.0.1")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}))
	c := client(t, g)

	refused(t, c, private.URL)
	refused(t, c, privateTLS.URL) // https goes through CONNECT
	refused(t, c, "http://[::1]:80/")
	refused(t, c, "http://[::ffff:127.0.0.1]:80/")
	refused(t, c, "http://rebind.example/")
	refused(t, c, "https://rebind.example/")
	refused(t, c, "http://mixed.example/")
	refused(t, c, allowed.URL+"/?to="+private.URL)
	refused(t, c, allowed.URL+"/?to=http://internal.example/admin")
	if lookups == 0 {
		t.Error("the resolver was never asked")
	}
	if body, err := fetch(c, allowed.URL+"/?to=/?to=/end"); err == nil && body == "secret" {
		t.Error("reached the private server")
	}
}

func TestProxyNeedsPassword(t *testing.T) {
	p, err := Start(New())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	response, err := http.Get("http://" + p.URL.Host + "/")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusProxyAuthRequired {
		t.Errorf("status %d", response.StatusCode)
	}
}
