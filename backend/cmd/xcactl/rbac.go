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

func parseRBAC(args []string) (authorization.Operation, bool, error) {
	var op authorization.Operation
	if len(args) == 0 {
		return op, false, errors.New("usage: xcactl rbac bootstrap|recover|grant|revoke|disable-account [options]")
	}
	op.Action = args[0]
	flags := flag.NewFlagSet(op.Action, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&op.UserID, "user-id", "", "stable account UUID")
	flags.StringVar(&op.AssignmentID, "assignment-id", "", "role assignment UUID")
	flags.StringVar(&op.Operator, "operator", "", "audited operator identifier")
	flags.StringVar(&op.Reason, "reason", "", "audited reason")
	role := flags.String("role", "", "global role to grant")
	confirm := flags.String("confirm", "", "confirmation must match the action")
	allow := flags.Bool("allow-production", false, "allow operation in production")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		return op, false, authorization.ErrInvalid
	}
	op.Role = authorization.Role(*role)
	if !op.Valid() || *confirm != op.Action {
		return op, false, errors.New("valid identifiers, --operator, --reason and --confirm <action> are required")
	}
	return op, *allow, nil
}

func runRBAC(ctx context.Context, args []string, lookup func(string) (string, bool), out, diagnostics io.Writer) error {
	op, allow, err := parseRBAC(args)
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
	result, err := authorization.New(pool).Operate(ctx, op)
	if err != nil {
		return err
	}
	if result.ID != "" {
		_, err = fmt.Fprintf(out, "assignment: %s\nrole: %s\n", result.ID, result.Role)
	} else {
		_, err = fmt.Fprintln(out, "account disabled")
	}
	if err != nil {
		return errors.New("cannot write result; inspect current authorization state before retrying")
	}
	return nil
}
