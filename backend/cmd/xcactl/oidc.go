package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/oidcstore"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/pgtls"
	"github.com/jackc/pgx/v5"
)

type oidcOptions struct {
	action          string
	operator        string
	reason          string
	client          oidcstore.Registration
	kid             string
	allowProduction bool
}

var errOIDCUsage = errors.New("usage: xcactl oidc create|show|rotate-secret|revoke-secret|disable|rotate-key|revoke-key|provider-status|pause|resume|decommission|finalize|finalize-with-failures [options]")

var oidcCredentialLabel = regexp.MustCompile(`(?i)(secret|code_verifier)\s*[:=]`)

// A repeated target or confirmation must never silently replace the first value.
// 禁止重复的目标或确认参数悄然覆盖首次输入。
func once(target *string) func(string) error {
	seen := false
	return func(value string) error {
		if seen || value == "" {
			return errOIDCUsage
		}
		*target, seen = value, true
		return nil
	}
}

func uriList(target *[]string) func(string) error {
	return func(value string) error {
		*target = append(*target, value)
		return nil
	}
}

func parseOIDC(args []string) (oidcOptions, error) {
	var opts oidcOptions
	if len(args) == 0 {
		return opts, errOIDCUsage
	}
	opts.action = args[0]
	flags := flag.NewFlagSet(opts.action, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var allow, preauthorized, confirm string
	flags.BoolFunc("allow-production", "allow operation in production", once(&allow))
	if opts.action != "show" && opts.action != "provider-status" {
		flags.Func("operator", "audited operator identifier", once(&opts.operator))
		flags.Func("reason", "audited reason", once(&opts.reason))
		flags.Func("confirm", "confirmation must match the action", once(&confirm))
	}
	scopes := "openid"
	switch opts.action {
	case "create":
		flags.Func("name", "application name", once(&opts.client.Name))
		flags.Func("description", "application description", once(&opts.client.Description))
		flags.Func("redirect-uri", "exact callback (repeatable)", uriList(&opts.client.RedirectURIs))
		flags.Func("post-logout-uri", "exact logout callback (repeatable)", uriList(&opts.client.PostLogoutURIs))
		flags.Func("backchannel-uri", "logout receiver", once(&opts.client.BackchannelURI))
		flags.Func("scopes", "space-separated scopes", once(&scopes))
		flags.BoolFunc("preauthorized", "approve first-party access without email", once(&preauthorized))
		fallthrough
	case "show", "rotate-secret", "revoke-secret", "disable":
		flags.Func("id", "client ID", once(&opts.client.ID))
	case "revoke-key":
		flags.Func("kid", "signing key ID", once(&opts.kid))
	case "rotate-key", "provider-status", "pause", "resume", "decommission", "finalize", "finalize-with-failures":
	default:
		return opts, errOIDCUsage
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 ||
		(allow != "" && allow != "true" && allow != "false") ||
		(preauthorized != "" && preauthorized != "true" && preauthorized != "false") {
		return oidcOptions{}, errOIDCUsage
	}
	opts.allowProduction = allow == "true"
	if opts.action != "show" && opts.action != "provider-status" {
		opts.operator = strings.TrimSpace(opts.operator)
		opts.reason = strings.TrimSpace(opts.reason)
		if !validAttribution(opts.operator, opts.reason) || oidcCredentialLabel.MatchString(opts.operator) ||
			oidcCredentialLabel.MatchString(opts.reason) || confirm != opts.action {
			return oidcOptions{}, errors.New("valid --operator, --reason and --confirm <action> are required")
		}
	}
	switch opts.action {
	case "revoke-key":
		if raw, err := base64.RawURLEncoding.Strict().DecodeString(opts.kid); err != nil || len(opts.kid) != 22 || len(raw) != 16 {
			return oidcOptions{}, errors.New("valid --kid is required")
		}
	case "rotate-key", "provider-status", "pause", "resume", "decommission", "finalize", "finalize-with-failures":
	case "create":
		opts.client.Scopes = strings.Split(scopes, " ")
		opts.client.Preauthorized = preauthorized == "true"
	default:
		if !oidcstore.ValidClientID(opts.client.ID) {
			return oidcOptions{}, errors.New("valid --id is required")
		}
	}
	return opts, nil
}

func runOIDC(ctx context.Context, args []string, lookup func(string) (string, bool), out, diagnostics io.Writer) error {
	opts, err := parseOIDC(args)
	if err != nil {
		return err
	}
	if env, ok := lookup("APP_ENV"); !ok || env == "" {
		return errors.New("OIDC operations require an explicit APP_ENV")
	}
	cfg, err := config.Load(lookup)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(diagnostics, "APP_ENV=%s\n", cfg.Environment); err != nil {
		return errors.New("cannot write diagnostics")
	}
	production := cfg.Environment == "production"
	if production && !opts.allowProduction {
		return errors.New("production requires --allow-production")
	}
	if cfg.OIDCIssuer == "" || len(cfg.OIDCKey) != 32 {
		return errors.New("OIDC configuration is required")
	}
	if opts.action == "create" && !opts.client.Valid(production) {
		return errors.New("invalid OIDC registration")
	}
	var rotation *oidcstore.Rotation
	if opts.action == "rotate-key" {
		rotation, err = oidcstore.NewRotation(cfg.OIDCIssuer, cfg.OIDCKey)
		if err != nil {
			return errors.New("cannot prepare OIDC signing key")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, cfg.DependencyTimeout)
	defer cancel()
	pool, err := pgtls.NewPool(ctx, cfg.DatabaseURL, production)
	if err != nil {
		return errors.New("database operation failed")
	}
	defer pool.Close()
	var result any
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var err error
		result, err = opts.execute(ctx, tx, cfg.OIDCIssuer, cfg.OIDCKey, production, rotation)
		return err
	})
	if err != nil {
		return errors.New("OIDC operation failed; inspect state before retrying")
	}
	if err := json.NewEncoder(out).Encode(result); err != nil {
		return errors.New("cannot write result; inspect state and rotate any lost client secret")
	}
	return nil
}

type oidcResult struct {
	ID     string `json:"client_id,omitempty"`
	Secret string `json:"client_secret,omitempty"`
	KeyID  string `json:"kid,omitempty"`
}

func (o oidcOptions) execute(ctx context.Context, tx pgx.Tx, issuer string, key []byte, production bool, rotation *oidcstore.Rotation) (any, error) {
	if o.action == "provider-status" {
		return oidcstore.Status(ctx, tx)
	}
	if o.action == "show" {
		return oidcstore.Show(ctx, tx, o.client.ID)
	}
	if err := audit.AttributeCLI(ctx, tx, o.operator, o.reason); err != nil {
		return nil, err
	}
	result := oidcResult{ID: o.client.ID, KeyID: o.kid}
	var err error
	switch o.action {
	case "pause", "resume", "decommission", "finalize", "finalize-with-failures":
		return oidcstore.Transition(ctx, tx, o.action, issuer, key)
	case "create":
		var state string
		if err = tx.QueryRow(ctx, `SELECT state FROM oidc_provider FOR SHARE`).Scan(&state); err != nil || state != "active" {
			return nil, errors.New("provider not active")
		}
		result.Secret, err = oidcstore.Create(ctx, tx, o.client, production)
	case "rotate-secret":
		result.Secret, err = oidcstore.RotateSecret(ctx, tx, o.client.ID)
	case "revoke-secret":
		err = oidcstore.RevokeSecret(ctx, tx, o.client.ID)
	case "disable":
		err = oidcstore.Disable(ctx, tx, o.client.ID)
	case "rotate-key":
		result.KeyID, err = rotation.Apply(ctx, tx)
	case "revoke-key":
		err = oidcstore.RevokeKey(ctx, tx, issuer, o.kid)
	default:
		return nil, errOIDCUsage
	}
	return result, err
}
