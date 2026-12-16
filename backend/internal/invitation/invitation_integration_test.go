//go:build integration

package invitation_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func invitationDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func waitForContenders(t *testing.T, blocker pgx.Tx, want int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		var waiting int
		err := blocker.QueryRow(ctx, `SELECT count(DISTINCT pid) FROM pg_locks
			WHERE NOT granted AND pg_backend_pid() = ANY(pg_blocking_pids(pid))`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting >= want {
			return
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatalf("only %d of %d competing transactions reached the lock", waiting, want)
		}
	}
}

func TestInvitationLifecycle(t *testing.T) {
	ctx := t.Context()
	pool := invitationDB(t)
	store := invitation.NewStore(pool)
	input := invitation.CreateInput{Email: "  Member@Example.org ", LoginName: " Member-1 ", DisplayName: " 成员 "}
	created, token, err := store.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) != 43 || created.Email != "member@example.org" || created.LoginName != "member-1" || created.DisplayName != "成员" || created.Status != "active" {
		t.Fatal("create returned invalid normalized fields or credential")
	}
	if created.ExpiresAt.Sub(created.CreatedAt) != 7*24*time.Hour {
		t.Fatal("invitation does not have the default seven-day lifetime")
	}
	var stored []byte
	if err := pool.QueryRow(ctx, `SELECT token_digest FROM invitations WHERE id = $1`, created.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(token))
	if string(stored) != string(digest[:]) {
		t.Fatal("stored credential is not the token digest")
	}
	item, err := store.Get(ctx, created.ID)
	if err != nil || item.Status != "active" || item.ID != created.ID {
		t.Fatalf("get active invitation: %v", err)
	}
	if _, _, err := store.Create(ctx, input); !errors.Is(err, invitation.ErrConflict) {
		t.Fatalf("duplicate invitation: %v", err)
	}
	if err := store.Revoke(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	item, err = store.Get(ctx, created.ID)
	if err != nil || item.Status != "revoked" {
		t.Fatalf("get revoked invitation: %v", err)
	}
	if err := store.Revoke(ctx, created.ID); !errors.Is(err, invitation.ErrNotRevocable) {
		t.Fatalf("repeat revoke: %v", err)
	}
	replacement, _, err := store.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE invitations SET created_at = now() - interval '8 days', expires_at = now() - interval '1 day' WHERE id = $1`, replacement.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.Revoke(ctx, replacement.ID); !errors.Is(err, invitation.ErrNotRevocable) {
		t.Fatalf("expired invitation was revocable: %v", err)
	}
	if _, _, err := store.Create(ctx, input); err != nil {
		t.Fatalf("expired slot not released: %v", err)
	}
	item, err = store.Get(ctx, replacement.ID)
	if err != nil || item.Status != "expired" {
		t.Fatalf("get expired invitation: %v", err)
	}
	if _, err := store.Get(ctx, "not-a-uuid"); !errors.Is(err, invitation.ErrNotFound) {
		t.Fatalf("invalid ID: %v", err)
	}
	custom, _, err := store.Create(ctx, invitation.CreateInput{
		Email: "custom@example.org", LoginName: "custom", DisplayName: "Custom", TTL: 12*time.Hour + 30*time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	if custom.ExpiresAt.Sub(custom.CreatedAt) != 12*time.Hour+30*time.Minute {
		t.Fatal("custom TTL not applied")
	}
}

func TestInvitationOptionalNamesAndReservations(t *testing.T) {
	ctx := t.Context()
	pool := invitationDB(t)
	store := invitation.NewStore(pool)
	generated := regexp.MustCompile(`^user-[0-9a-f]{16}$`)
	input := invitation.CreateInput{Email: "private.local+tag@example.org"}
	first, _, err := store.Create(ctx, input)
	if err != nil || !generated.MatchString(first.LoginName) || first.DisplayName != first.LoginName {
		t.Fatalf("email-only invitation did not receive an initial login and display name: %v", err)
	}
	if _, _, err := store.Create(ctx, invitation.CreateInput{Email: "other@example.org", LoginName: first.LoginName}); !errors.Is(err, invitation.ErrConflict) {
		t.Fatalf("generated login was not reserved: %v", err)
	}
	if err := store.Revoke(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	input.TTL = time.Hour
	entries := []invitation.BatchEntry{
		{Input: input, RequestID: "80000000-0000-4000-a000-000000000001"},
		{Input: invitation.CreateInput{Email: "other@example.org", LoginName: " \t", DisplayName: "Public", TTL: time.Hour}, RequestID: "80000000-0000-4000-a000-000000000002"},
		{Input: invitation.CreateInput{Email: "third@example.org", LoginName: "reserved", DisplayName: "  ", TTL: time.Hour}, RequestID: "80000000-0000-4000-a000-000000000003"},
	}
	before := slices.Clone(entries)
	var created []invitation.BatchResult
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var err error
		created, err = invitation.CreateBatchInTx(ctx, tx, entries)
		return err
	})
	if err != nil || len(created) != len(entries) || !reflect.DeepEqual(entries, before) {
		t.Fatalf("batch creation failed or changed the caller's entries: %v", err)
	}
	for i, row := range created {
		item, err := store.Get(ctx, row.ID)
		if err != nil || item.Email != entries[i].Input.Email {
			t.Fatalf("incorrect batch identity at position %d: %v", i+1, err)
		}
		if i < 2 && (!generated.MatchString(item.LoginName) || item.LoginName == first.LoginName) {
			t.Fatal("missing a fresh login for a recipient without a username")
		}
		if i == 2 && item.LoginName != "reserved" {
			t.Fatal("explicit login was replaced")
		}
		if i == 1 && item.DisplayName != "Public" || i != 1 && item.DisplayName != item.LoginName {
			t.Fatal("display name did not respect the independent override")
		}
	}
}

func TestRevocationDoesNotReleaseCreationRequest(t *testing.T) {
	ctx := t.Context()
	pool := invitationDB(t)
	var actor string
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, login_name, display_name)
		VALUES ('manager@example.org', 'manager', 'Manager') RETURNING id::text`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	requestID := "61fec92f-8e1e-417c-b4d3-52626915770e"
	input := invitation.CreateInput{Email: "new@example.org", LoginName: "new-user", DisplayName: "Member", TTL: time.Hour}
	var original string
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := audit.AttributeWeb(ctx, tx, actor, "Approved"); err != nil {
			return err
		}
		created, _, err := invitation.CreateInTx(ctx, tx, input, &requestID)
		original = created.ID
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := invitation.NewStore(pool).Revoke(ctx, original); err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := audit.AttributeWeb(ctx, tx, actor, "Approved"); err != nil {
			return err
		}
		created, token, err := invitation.CreateInTx(ctx, tx, input, &requestID)
		if token != "" || created.ID != "" {
			t.Error("replayed request exposed an invitation or a credential")
		}
		return err
	})
	if !errors.Is(err, invitation.ErrConflict) {
		t.Fatalf("request replay after revocation: %v", err)
	}
	var stillRevoked bool
	err = pool.QueryRow(ctx, `SELECT i.id = $1 AND i.revoked_at IS NOT NULL AND a.actor_id = $2 AND a.correlation_id <> i.request_id
		FROM invitations i JOIN audit_events a ON a.invitation_id = i.id AND a.operation = 'invitation.created'
		WHERE i.request_id = $3`, original, actor, requestID).Scan(&stillRevoked)
	if err != nil || !stillRevoked {
		t.Fatalf("request no longer identifies the original invitation: %v", err)
	}
}

func TestOppositeInvitationBatchOrdersSerialize(t *testing.T) {
	ctx := t.Context()
	pool := invitationDB(t)
	first := invitation.BatchEntry{Input: invitation.CreateInput{Email: "a@example.org", LoginName: "z", DisplayName: "First", TTL: time.Hour}, RequestID: "80000000-0000-4000-a000-000000000001"}
	last := invitation.BatchEntry{Input: invitation.CreateInput{Email: "b@example.org", LoginName: "y", DisplayName: "Last", TTL: time.Hour}, RequestID: "80000000-0000-4000-a000-000000000002"}
	blocker, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback(ctx)
	if err = invitation.LockKeys(ctx, blocker, first.Input.Email, first.Input.LoginName); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for _, rows := range [][]invitation.BatchEntry{{first, last}, {last, first}} {
		go func() {
			results <- pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
				created, err := invitation.CreateBatchInTx(ctx, tx, rows)
				if (err == nil && len(created) != 2) || (err != nil && len(created) != 0) {
					t.Error("partial batch result")
				}
				return err
			})
		}()
	}
	waitForContenders(t, blocker, 2)
	if err = blocker.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, invitation.ErrConflict) || b == nil && errors.Is(a, invitation.ErrConflict)) {
		t.Fatalf("expected one winner and one conflict, got %v and %v", a, b)
	}
}

func TestConcurrentInvitationCreation(t *testing.T) {
	pool := invitationDB(t)
	store := invitation.NewStore(pool)
	for _, field := range []string{"email", "login"} {
		t.Run(field, func(t *testing.T) {
			ctx := t.Context()
			blocker, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer blocker.Rollback(context.Background())
			if err := invitation.LockKeys(ctx, blocker, "same@example.org", "same-login"); err != nil {
				t.Fatal(err)
			}
			var wg sync.WaitGroup
			results := make(chan error, 12)
			for i := range 12 {
				wg.Go(func() {
					input := invitation.CreateInput{Email: " SAME@example.org ", LoginName: " Same-Login ", DisplayName: "Member"}
					if field == "email" {
						input.LoginName = fmt.Sprintf("email-case-%d", i)
					} else {
						input.Email = fmt.Sprintf("login-case-%d@example.org", i)
					}
					created, token, err := store.Create(ctx, input)
					if err != nil && (token != "" || created.ID != "") {
						t.Error("a rejected create returned a credential or invitation")
					}
					results <- err
				})
			}
			waitForContenders(t, blocker, 2)
			if err := blocker.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			wg.Wait()
			close(results)
			successes := 0
			for err := range results {
				if err == nil {
					successes++
				} else if !errors.Is(err, invitation.ErrConflict) {
					t.Fatalf("unexpected create error: %v", err)
				}
			}
			if successes != 1 {
				t.Fatalf("got %d successful creates, want one", successes)
			}
		})
	}
}

func TestConcurrentRevocationAndExpiry(t *testing.T) {
	pool := invitationDB(t)
	store := invitation.NewStore(pool)
	for _, first := range []string{"revoked", "expired"} {
		t.Run(first, func(t *testing.T) {
			ctx := t.Context()
			item, _, err := store.Create(ctx, invitation.CreateInput{
				Email: first + "@example.org", LoginName: first, DisplayName: "Member",
			})
			if err != nil {
				t.Fatal(err)
			}
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(context.Background())
			if first == "revoked" {
				err = invitation.RevokeInTx(ctx, tx, item.ID, nil)
			} else {
				_, err = tx.Exec(ctx, `SELECT id FROM invitations WHERE id = $1 FOR UPDATE`, item.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			result := make(chan error, 1)
			go func() { result <- store.Revoke(ctx, item.ID) }()
			waitForContenders(t, tx, 1)
			if first == "expired" {
				if _, err := tx.Exec(ctx, `UPDATE invitations SET expires_at = clock_timestamp() WHERE id = $1`, item.ID); err != nil {
					t.Fatal(err)
				}
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if err := <-result; !errors.Is(err, invitation.ErrNotRevocable) {
				t.Fatalf("unexpected result of competing revoke: %v", err)
			}
			final, err := store.Get(ctx, item.ID)
			if err != nil || final.Status != first {
				t.Fatalf("expected %s status, got %s: %v", first, final.Status, err)
			}
			var events int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE invitation_id = $1 AND operation = 'invitation.revoked'`, item.ID).Scan(&events); err != nil {
				t.Fatal(err)
			}
			if (first == "revoked" && events != 1) || (first == "expired" && events != 0) {
				t.Fatalf("%d revocation events for %s invitation", events, first)
			}
		})
	}
}

func TestActivationPreventsReissueAndRevocation(t *testing.T) {
	ctx := t.Context()
	pool := invitationDB(t)
	store := invitation.NewStore(pool)
	input := invitation.CreateInput{Email: "member@example.org", LoginName: "member", DisplayName: "Member"}
	item, _, err := store.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := invitation.LockKeys(ctx, tx, input.Email, input.LoginName); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, _, err := store.Create(ctx, input)
		result <- err
	}()
	waitForContenders(t, tx, 1)
	var userID string
	if err := tx.QueryRow(ctx, `INSERT INTO users (email, login_name, display_name) VALUES ($1, $2, $3) RETURNING id::text`,
		input.Email, input.LoginName, input.DisplayName).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE invitations SET used_at = now(), active_slot = false, user_id = $1 WHERE id = $2`, userID, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, invitation.ErrConflict) {
		t.Fatalf("reissue after activation: %v", err)
	}
	if err := store.Revoke(ctx, item.ID); !errors.Is(err, invitation.ErrNotRevocable) {
		t.Fatalf("revoke used invitation: %v", err)
	}
	used, err := store.Get(ctx, item.ID)
	if err != nil || used.Status != "used" || used.UserID == nil || *used.UserID != userID {
		t.Fatalf("get used invitation: %v", err)
	}
	for _, candidate := range []invitation.CreateInput{
		{Email: input.Email, LoginName: "different", DisplayName: "Member"},
		{Email: "different@example.org", LoginName: input.LoginName, DisplayName: "Member"},
	} {
		if _, _, err := store.Create(ctx, candidate); !errors.Is(err, invitation.ErrConflict) {
			t.Fatalf("existing account conflict: %v", err)
		}
	}
}
