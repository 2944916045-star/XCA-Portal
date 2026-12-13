package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"slices"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	address = "127.0.0.1:4114"
	origin  = "http://" + address
	primary = "qa-client"
	other   = "qa-alt"
)

func main() {
	issuer := os.Getenv("XCA_OIDC_TEST_ISSUER")
	secret, alt := os.Getenv("XCA_OIDC_TEST_SECRET"), os.Getenv("XCA_OIDC_TEST_ALT_SECRET")
	if os.Getenv("APP_ENV") != "test" || issuer != "http://localhost:4112" || secret == "" || alt == "" || secret == alt {
		os.Exit(2)
	}
	rp, err := discover(issuer, secret, alt)
	if err != nil {
		os.Exit(3)
	}
	server := http.Server{
		Addr: address, Handler: rp, ErrorLog: log.New(io.Discard, "", 0),
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second,
		WriteTimeout: 12 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 16384,
	}
	if server.ListenAndServe() != nil {
		os.Exit(4)
	}
}

type boundedTransport struct{ *http.Transport }

func (t boundedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := t.Transport.RoundTrip(r)
	if err == nil {
		resp.Body = http.MaxBytesReader(nil, resp.Body, 128<<10)
	}
	return resp, err
}

type relyingParty struct {
	client    *http.Client
	provider  *oidc.Provider
	clients   map[string]*oauth2.Config
	verifiers map[string]*oidc.IDTokenVerifier
	metadata  metadata
	store     browserStore
}

type metadata struct {
	Keys          string   `json:"jwks_uri"`
	Logout        string   `json:"end_session_endpoint"`
	Backchannel   bool     `json:"backchannel_logout_supported"`
	SessionLogout bool     `json:"backchannel_logout_session_supported"`
	Revocation    string   `json:"revocation_endpoint"`
	Algorithms    []string `json:"id_token_signing_alg_values_supported"`
}

func discover(issuer, secret, alt string) (*relyingParty, error) {
	client := &http.Client{
		Timeout:       3 * time.Second,
		Transport:     boundedTransport{&http.Transport{MaxConnsPerHost: 8, MaxResponseHeaderBytes: 16384, IdleConnTimeout: 15 * time.Second}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	provider, err := oidc.NewProvider(oidc.ClientContext(context.Background(), client), issuer)
	if err != nil {
		return nil, err
	}
	var m metadata
	if err := provider.Claims(&m); err != nil || !slices.Contains(m.Algorithms, oidc.RS256) || !m.Backchannel || !m.SessionLogout {
		return nil, errors.New("invalid provider metadata")
	}
	endpoint := provider.Endpoint()
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	for _, raw := range []string{endpoint.AuthURL, endpoint.TokenURL, provider.UserInfoEndpoint(), m.Keys, m.Logout, m.Revocation} {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme+"://"+u.Host != issuer || u.User != nil || u.Path == "" || u.RawQuery != "" || u.Fragment != "" {
			return nil, errors.New("unexpected provider endpoint")
		}
	}
	rp := &relyingParty{
		client: client, provider: provider, metadata: m,
		clients: make(map[string]*oauth2.Config), verifiers: make(map[string]*oidc.IDTokenVerifier),
		store: browserStore{visits: make(map[visitKey]*visit), logouts: make(map[string]notification)},
	}
	for id, key := range map[string]string{primary: secret, other: alt} {
		rp.clients[id] = &oauth2.Config{ClientID: id, ClientSecret: key, Endpoint: endpoint, RedirectURL: origin + "/callback"}
		rp.verifiers[id] = provider.Verifier(&oidc.Config{ClientID: id, SupportedSigningAlgs: []string{oidc.RS256}})
	}
	return rp, nil
}
