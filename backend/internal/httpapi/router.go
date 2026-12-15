package httpapi

import (
	"net/http"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/emailcode"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/passkey"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/gallery"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/accounthttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/activityhttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/authhttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/galleryhttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/oidchttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/passkeyhttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/rbachttp"
	"github.com/jackc/pgx/v5/pgxpool"
)

type router struct {
	accounts   http.Handler
	activities http.Handler
	gallery    http.Handler
	provider   http.Handler
	auth       http.Handler
	passkeys   http.Handler
	probes     http.Handler
	rbac       http.Handler
}

func NewAuthHandler(pool *pgxpool.Pool, service *emailcode.Service, cfg config.Config) (http.Handler, error) {
	passkeys, err := passkey.NewPasskeys(pool, cfg)
	if err != nil {
		return nil, err
	}
	cookies := transport.NewSessionCookie(cfg.Environment == "production", cfg.SessionTTL)
	sessions := session.NewSessions(pool, cfg.SessionTTL)
	authz := authorization.NewWithProof(pool, passkeys.ConsumeBoundStepUp)
	activities := activity.New(authz, cfg.OTPHMACKey, cfg.PublicOrigin)
	return &router{
		provider:   oidchttp.New(pool, cookies, &cfg, service, passkeys),
		activities: activityhttp.New(activities, passkeys, cookies, &cfg),
		gallery:    galleryhttp.New(gallery.New(pool), sessions, cookies, cfg),
		rbac:       rbachttp.New(authz, passkeys, cookies, &cfg),
		accounts:   accounthttp.New(account.NewWithProfileCodes(pool, service), cookies, &cfg),
		auth:       authhttp.New(service, sessions, passkeys.ManagementEnabled(), &cfg, cookies),
		passkeys:   passkeyhttp.New(passkeys, &cfg, cookies, sessions),
		probes:     NewHandler(pool.Ping, cfg.DependencyTimeout, cfg.MaxBodyBytes),
	}, nil
}

func (h *router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.provider != nil && oidchttp.Matches(r.URL.Path) {
		h.provider.ServeHTTP(w, r)
		return
	}
	if h.activities != nil && activityhttp.Matches(r.URL.Path) {
		h.activities.ServeHTTP(w, r)
		return
	}
	if rbachttp.Matches(r.URL.Path) {
		h.rbac.ServeHTTP(w, r)
		return
	}
	switch r.URL.Path {
	case accounthttp.MePath, accounthttp.ProfilePath, accounthttp.ProfileCodePath, accounthttp.MembershipPath, accounthttp.DepartmentsPath:
		h.accounts.ServeHTTP(w, r)
	case galleryhttp.Projects, galleryhttp.Mine, galleryhttp.Reviews:
		h.gallery.ServeHTTP(w, r)
	case passkeyhttp.ListPath, passkeyhttp.RegistrationOptionsPath, passkeyhttp.RegistrationVerifyPath, passkeyhttp.RevokePath,
		passkeyhttp.AuthenticationOptionsPath, passkeyhttp.AuthenticationVerifyPath, passkeyhttp.CapabilitiesPath,
		passkeyhttp.StepUpOptionsPath, passkeyhttp.StepUpVerifyPath:
		h.passkeys.ServeHTTP(w, r)
	case authhttp.EmailCodePath, authhttp.EmailVerifyPath, authhttp.SessionPath, authhttp.LogoutPath, authhttp.AbandonPath:
		h.auth.ServeHTTP(w, r)
	default:
		h.probes.ServeHTTP(w, r)
	}
}
