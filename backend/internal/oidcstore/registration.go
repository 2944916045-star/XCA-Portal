package oidcstore

import (
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
)

// Registration is immutable; a new callback policy requires a new client.
// 注册信息不可变，更改回调策略须注册新客户端。
type Registration struct {
	ID             string   `json:"client_id"`
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	RedirectURIs   []string `json:"redirect_uris"`
	PostLogoutURIs []string `json:"post_logout_uris"`
	BackchannelURI string   `json:"backchannel_uri"`
	Scopes         []string `json:"scopes"`
	Preauthorized  bool     `json:"preauthorized"`
}

var (
	clientID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,41}$`)
	dnsLabel = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	uriPath  = regexp.MustCompile(`^(/[A-Za-z0-9._~-]*)*$`)
)

func ValidClientID(id string) bool {
	return clientID.MatchString(id) && audit.SafeText(id)
}

func (r Registration) Valid(production bool) bool {
	if !ValidClientID(r.ID) || strings.TrimSpace(r.Name) == "" || utf8.RuneCountInString(r.Name) > 120 ||
		utf8.RuneCountInString(r.Description) > 500 || !audit.SafeText(r.Name) || !audit.SafeText(r.Description) {
		return false
	}
	if !slices.Contains(r.Scopes, "openid") || len(r.Scopes) > 3 {
		return false
	}
	for i, scope := range r.Scopes {
		if slices.Contains(r.Scopes[:i], scope) {
			return false
		}
		switch scope {
		case "openid", "profile":
		case "email":
			if r.Preauthorized {
				return false
			}
		default:
			return false
		}
	}
	if len(r.RedirectURIs) == 0 || (r.BackchannelURI != "" && !ValidURI(r.BackchannelURI, production)) {
		return false
	}
	for _, list := range [][]string{r.RedirectURIs, r.PostLogoutURIs} {
		if len(list) > 16 {
			return false
		}
		for i, raw := range list {
			if slices.Contains(list[:i], raw) || !ValidURI(raw, production) {
				return false
			}
		}
	}
	return true
}

// ValidURI rejects ambiguous callback URLs without normalizing them or resolving DNS.
// ValidURI 拒绝有歧义的回调地址，不进行地址规范化或 DNS 解析。
func ValidURI(raw string, production bool) bool {
	if len(raw) > 2048 || strings.ContainsAny(raw, `%*?#\`) || !audit.SafeText(raw) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.String() != raw ||
		!uriPath.MatchString(u.Path) || strings.Contains(u.Path, "//") || strings.HasSuffix(u.Host, ":") {
		return false
	}
	for part := range strings.SplitSeq(u.Path, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || port[0] == '0' || n == 0 {
			return false
		}
	}
	host := u.Hostname()
	ip, err := netip.ParseAddr(host)
	if err == nil {
		if ip.Is4In6() || ip.Is6() != strings.HasPrefix(u.Host, "[") {
			return false
		}
		if ip.IsLoopback() {
			return !production && (u.Scheme == "https" || u.Scheme == "http")
		}
		return u.Scheme == "https" && ip.IsGlobalUnicast() && !ip.IsPrivate()
	}
	if strings.EqualFold(host, "localhost") {
		return !production && (u.Scheme == "https" || u.Scheme == "http") && !strings.HasPrefix(u.Host, "[")
	}
	if u.Scheme != "https" || len(host) > 253 || !strings.Contains(host, ".") || strings.HasPrefix(u.Host, "[") {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	// A numeric final label may be parsed as an alternate IPv4 spelling by browsers.
	// 浏览器可能把末段为数字的主机名解析成另一种 IPv4 写法。
	last := host[strings.LastIndexByte(host, '.')+1:]
	return !(last[0] >= '0' && last[0] <= '9') && !strings.EqualFold(last, "localhost")
}
