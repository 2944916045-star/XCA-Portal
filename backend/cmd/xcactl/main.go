package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/pgtls"
	"github.com/jackc/pgx/v5"
)

const commandUsage = "usage: xcactl create|show|revoke|rbac|oidc [options]"

func wantsHelp(args []string) bool {
	return len(args) == 1 && (args[0] == "--help" || args[0] == "-h")
}

// A repeated target or confirmation must never silently replace the first value.
// 禁止重复的目标或确认参数悄然覆盖首次输入。
func once(target *string) func(string) error {
	seen := false
	return func(value string) error {
		if seen || value == "" {
			return errors.New("empty or repeated option")
		}
		*target, seen = value, true
		return nil
	}
}

type options struct {
	action          string
	input           invitation.CreateInput
	id              string
	operator        string
	reason          string
	allowProduction bool
}

func parseArgs(args []string) (options, error) {
	var opts options
	if len(args) == 0 || (args[0] != "create" && args[0] != "show" && args[0] != "revoke") {
		return opts, errors.New(commandUsage)
	}
	opts.action = args[0]
	flags := flag.NewFlagSet(opts.action, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&opts.allowProduction, "allow-production", false, "allow operation in production")
	if opts.action != "show" {
		flags.StringVar(&opts.operator, "operator", "", "audited operator identifier")
		flags.StringVar(&opts.reason, "reason", "", "audited reason")
	}
	if opts.action == "create" {
		flags.StringVar(&opts.input.Email, "email", "", "invitation email")
		flags.StringVar(&opts.input.LoginName, "login", "", "initial login name (random if omitted)")
		flags.StringVar(&opts.input.DisplayName, "display-name", "", "public display name (defaults to login)")
		flags.DurationVar(&opts.input.TTL, "ttl", invitation.DefaultTTL, "invitation validity duration")
	} else {
		flags.StringVar(&opts.id, "id", "", "invitation UUID")
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		return options{}, errors.New("invalid command options")
	}
	if opts.action != "show" {
		opts.operator = strings.TrimSpace(opts.operator)
		opts.reason = strings.TrimSpace(opts.reason)
		if !validAttribution(opts.operator, opts.reason) {
			return options{}, errors.New("valid --operator and --reason are required")
		}
	}
	if opts.action == "create" {
		if _, err := invitation.NormalizeCreate(opts.input); err != nil {
			return options{}, err
		}
	} else if opts.id == "" {
		return options{}, errors.New("invitation --id is required")
	}
	return opts, nil
}

func validAttribution(operator, reason string) bool {
	return operator != "" && reason != "" && utf8.RuneCountInString(operator) <= 120 &&
		utf8.RuneCountInString(reason) <= 240 && audit.SafeText(operator) && audit.SafeText(reason)
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.LookupEnv, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, lookup func(string) (string, bool), out, diagnostics io.Writer) error {
	if wantsHelp(args) {
		_, err := fmt.Fprintln(out, commandUsage+"\n"+rbacHelp)
		return err
	}
	if len(args) > 0 {
		switch args[0] {
		case "rbac":
			return runRBAC(ctx, args[1:], lookup, out, diagnostics)
		case "oidc":
			return runOIDC(ctx, args[1:], lookup, out, diagnostics)
		}
	}
	opts, err := parseArgs(args)
	if err != nil {
		return err
	}
	cfg, err := config.Load(lookup)
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(diagnostics, "APP_ENV=%s\n", cfg.Environment); err != nil {
		return errors.New("cannot write diagnostics")
	}
	if cfg.Environment == "production" && !opts.allowProduction {
		return errors.New("production requires --allow-production")
	}
	ctx, cancel := context.WithTimeout(ctx, cfg.DependencyTimeout)
	defer cancel()
	pool, err := pgtls.NewPool(ctx, cfg.DatabaseURL, cfg.Environment == "production")
	if err != nil {
		return errors.New("database operation failed")
	}
	defer pool.Close()
	if opts.action == "show" {
		item, err := invitation.NewStore(pool).Get(ctx, opts.id)
		if err != nil {
			return safeError(err)
		}
		if _, err := fmt.Fprintf(out, "id: %s\nemail: %s\nlogin: %s\ndisplay-name: %s\nstatus: %s\ncreated-at: %s\nexpires-at: %s\n",
			item.ID, item.Email, item.LoginName, item.DisplayName, item.Status,
			item.CreatedAt.UTC().Format(time.RFC3339Nano), item.ExpiresAt.UTC().Format(time.RFC3339Nano)); err != nil {
			return errors.New("cannot write invitation")
		}
		return nil
	}
	var created invitation.Invitation
	var token string
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := audit.AttributeCLI(ctx, tx, opts.operator, opts.reason); err != nil {
			return err
		}
		if opts.action == "revoke" {
			return invitation.RevokeInTx(ctx, tx, opts.id, nil)
		}
		var err error
		created, token, err = invitation.CreateInTx(ctx, tx, opts.input, nil)
		return err
	})
	if err != nil {
		return safeError(err)
	}
	if opts.action == "create" {
		if _, err := fmt.Fprintf(out, "id: %s\nemail: %s\nlogin: %s\ndisplay-name: %s\nexpires-at: %s\ntoken (shown once): %s\n",
			created.ID, created.Email, created.LoginName, created.DisplayName, created.ExpiresAt.UTC().Format(time.RFC3339Nano), token); err != nil {
			return errors.New("cannot write invitation; token cannot be recovered")
		}
	} else if _, err := fmt.Fprintln(out, "invitation revoked"); err != nil {
		return errors.New("cannot write result")
	}
	return nil
}

func safeError(err error) error {
	switch {
	case errors.Is(err, invitation.ErrInvalidInput), errors.Is(err, invitation.ErrConflict),
		errors.Is(err, invitation.ErrNotFound), errors.Is(err, invitation.ErrNotRevocable), errors.Is(err, invitation.ErrRoleApprovalRequired):
		return err
	default:
		return errors.New("database operation failed")
	}
}
