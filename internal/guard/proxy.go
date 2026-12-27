package guard

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

// BlockedHeader marks a plain HTTP answer that the proxy refused.
const BlockedHeader = "X-Keepit-Blocked"

// Proxy is a forward proxy on the loopback interface. Plugins and the server
// send every fetch of a user-supplied address through it.
type Proxy struct {
	// URL includes a password made at start, so other local programs cannot use it.
	URL    *url.URL
	guard  *Guard
	server *http.Server
	plain  *http.Transport
}

func Start(g *Guard) (*Proxy, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	secret := make([]byte, 24)
	rand.Read(secret)
	p := &Proxy{
		URL: &url.URL{Scheme: "http", Host: listener.Addr().String(),
			User: url.UserPassword("keepit", base64.RawURLEncoding.EncodeToString(secret))},
		guard: g,
		plain: &http.Transport{DialContext: g.Dial, DisableCompression: true, IdleConnTimeout: 30 * time.Second, MaxIdleConns: 4},
	}
	p.server = &http.Server{Handler: p, ReadHeaderTimeout: 30 * time.Second}
	go p.server.Serve(listener)
	return p, nil
}

func (p *Proxy) Close() error {
	p.plain.CloseIdleConnections()
	return p.server.Close()
}

func (p *Proxy) authorised(r *http.Request) bool {
	password, _ := p.URL.User.Password()
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("keepit:"+password))
	return subtle.ConstantTimeCompare([]byte(r.Header.Get("Proxy-Authorization")), []byte(want)) == 1
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case !p.authorised(r):
		w.Header().Set("Proxy-Authenticate", `Basic realm="KeepIt"`)
		w.WriteHeader(http.StatusProxyAuthRequired)
	case r.Method == http.MethodConnect:
		p.tunnel(w, r)
	case r.URL.Scheme == "http" && r.URL.Host != "":
		p.forward(w, r)
	default:
		http.Error(w, "only http and https are supported", http.StatusBadRequest)
	}
}

func (p *Proxy) tunnel(w http.ResponseWriter, r *http.Request) {
	upstream, dialErr := p.guard.Dial(r.Context(), "tcp", r.Host)
	client, buffered, err := http.NewResponseController(w).Hijack()
	if err != nil {
		if dialErr == nil {
			upstream.Close()
		}
		return
	}
	defer client.Close()
	if dialErr != nil {
		status := "502 Bad Gateway"
		if errors.Is(dialErr, ErrBlocked) {
			status = "403 " + Refused
		}
		io.WriteString(client, "HTTP/1.1 "+status+"\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	defer upstream.Close()
	if _, err := io.WriteString(client, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	go func() {
		io.Copy(upstream, buffered)
		done <- struct{}{}
	}()
	go func() {
		io.Copy(client, upstream)
		done <- struct{}{}
	}()
	<-done
}

func (p *Proxy) forward(w http.ResponseWriter, r *http.Request) {
	out := r.Clone(r.Context())
	out.RequestURI = ""
	removeHopHeaders(out.Header)
	response, err := p.plain.RoundTrip(out)
	if errors.Is(err, ErrBlocked) {
		w.Header().Set(BlockedHeader, "1")
		http.Error(w, Refused, http.StatusForbidden)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	removeHopHeaders(response.Header)
	response.Header.Del(BlockedHeader)
	for name, values := range response.Header {
		w.Header()[name] = values
	}
	w.WriteHeader(response.StatusCode)
	io.Copy(w, response.Body)
}

func removeHopHeaders(h http.Header) {
	for _, name := range []string{"Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "Proxy-Connection", "Te", "Trailer", "Transfer-Encoding", "Upgrade"} {
		h.Del(name)
	}
}
