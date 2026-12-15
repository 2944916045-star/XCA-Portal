package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/pgtls"
)

const rbacUsage = "usage: xcactl rbac bootstrap|recover|grant|grant-bundle|revoke|disable-account [options]"

const rbacHelp = rbacUsage + `
xcactl rbac bootstrap --user-id UUID --operator OPERATOR --reason REASON [--allow-production] --confirm bootstrap
xcactl rbac recover --user-id UUID --operator OPERATOR --reason REASON [--allow-production] --confirm recover
Both establish a global administrator, creating active membership only if absent.
Bootstrap requires no access_admin history. Recovery requires history and no effective global administrator.
Use rbac grant --role membership_admin|activity_admin or rbac grant-bundle --bundle operations_admin|full_admin with --user-id UUID.
Use rbac revoke --assignment-id UUID or rbac disable-account --user-id UUID.
Every action requires explicit APP_ENV, --operator, --reason and --confirm <action>. Production also requires --allow-production.`

func parseRBAC(args []string) (authorization.Operation, bool, error) {
	var op authorization.Operation
	if len(args) == 0 {
		return op, false, errors.New(rbacUsage)
	}
	op.Action = args[0]
	flags := flag.NewFlagSet(op.Action, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var role, confirm, allow string
	flags.Func("user-id", "stable account UUID", once(&op.UserID))
	flags.Func("assignment-id", "role assignment UUID", once(&op.AssignmentID))
	flags.Func("operator", "audited operator identifier", once(&op.Operator))
	flags.Func("reason", "audited reason", once(&op.Reason))
	flags.Func("role", "global role to grant", once(&role))
	flags.Func("bundle", "role bundle to grant", once(&op.Bundle))
	flags.Func("confirm", "confirmation must match the action", once(&confirm))
	flags.BoolFunc("allow-production", "allow operation in production", once(&allow))
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || (allow != "" && allow != "true" && allow != "false") {
		return op, false, authorization.ErrInvalid
	}
	op.Role = authorization.Role(role)
	if !op.Valid() || confirm != op.Action {
		return op, false, errors.New("valid identifiers, --operator, --reason and --confirm <action> are required")
	}
	return op, allow == "true", nil
}

func runRBAC(ctx context.Context, args []string, lookup func(string) (string, bool), out, diagnostics io.Writer) error {
	if wantsHelp(args) || len(args) == 2 && wantsHelp(args[1:]) {
		_, err := fmt.Fprintln(out, rbacHelp)
		return err
	}
	op, allow, err := parseRBAC(args)
	if err != nil {
		return err
	}
	return withAuthorization(ctx, allow, lookup, diagnostics, func(ctx context.Context, service *authorization.Service) error {
		if op.Action == "grant-bundle" {
			results, err := service.GrantBundle(ctx, op)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(out, "bundle: %s\nnew assignments: %d\n", op.Bundle, len(results)); err != nil {
				return errors.New("cannot write result; inspect current authorization state before retrying")
			}
			for _, result := range results {
				if _, err := fmt.Fprintf(out, "assignment: %s\nrole: %s\n", result.ID, result.Role); err != nil {
					return errors.New("cannot write result; inspect current authorization state before retrying")
				}
			}
			return nil
		}
		result, err := service.Operate(ctx, op)
		if err != nil {
			return err
		}
		if op.Action == "bootstrap" || op.Action == "recover" {
			_, err = fmt.Fprintf(out, "membership: active\nroles: membership_admin, activity_admin, access_admin\nassignment: %s\nrole: %s\n", result.ID, result.Role)
		} else if result.ID != "" {
			_, err = fmt.Fprintf(out, "assignment: %s\nrole: %s\n", result.ID, result.Role)
		} else {
			_, err = fmt.Fprintln(out, "account disabled")
		}
		if err != nil {
			return errors.New("cannot write result; inspect current authorization state before retrying")
		}
		return nil
	})
}

func withAuthorization(ctx context.Context, allow bool, lookup func(string) (string, bool), diagnostics io.Writer, work func(context.Context, *authorization.Service) error) error {
	if env, ok := lookup("APP_ENV"); !ok || env == "" {
		return errors.New("rbac requires an explicit APP_ENV")
	}
	cfg, err := config.Load(lookup)
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(diagnostics, "APP_ENV=%s\n", cfg.Environment); err != nil {
		return errors.New("cannot write diagnostics")
	}
	if cfg.Environment == "production" && !allow {
		return errors.New("production requires --allow-production")
	}
	ctx, cancel := context.WithTimeout(ctx, cfg.DependencyTimeout)
	defer cancel()
	pool, err := pgtls.NewPool(ctx, cfg.DatabaseURL, cfg.Environment == "production")
	if err != nil {
		return authorization.ErrUnavailable
	}
	defer pool.Close()
	return work(ctx, authorization.New(pool))
}
