//go:build integration

package activity_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func TestActivityCategorySelection(t *testing.T) {
	f := setupFixture(t)
	_, admin := f.createUser(t, "category-admin", true, authorization.ActivityAdmin)
	_, member := f.createUser(t, "category-member", true, "")
	preset, err := f.service.SaveCategory(f.ctx, admin, "", activity.ActivityCategoryInput{NameZH: "读书会", NameEN: "Book Club"})
	if err != nil {
		t.Fatal(err)
	}
	in := sampleDraft("category-test", nil, false)
	in.Categories = []string{"workshop", "missing"}
	if _, err := f.service.Create(f.ctx, admin, in); !errors.Is(err, activity.ErrInvalid) {
		t.Fatalf("create with an unknown category: %v", err)
	}
	in.Categories = []string{"workshop", preset.Code}
	created, err := f.service.Create(f.ctx, admin, in)
	if err != nil || !slices.Equal(created.Categories, in.Categories) {
		t.Fatalf("draft categories: %v, %v", created.Categories, err)
	}
	in.Categories = []string{"unknown"}
	if _, err := f.service.Update(f.ctx, admin, created.ID, created.Version, in); !errors.Is(err, activity.ErrInvalid) {
		t.Fatalf("update with an unknown category: %v", err)
	}
	in.Categories = []string{"other", "tech_talk", preset.Code}
	updated, err := f.service.Update(f.ctx, admin, created.ID, created.Version, in)
	if err != nil || !slices.Equal(updated.Categories, in.Categories) {
		t.Fatalf("updated categories: %v, %v", updated.Categories, err)
	}
	renamed, err := f.service.SaveCategory(f.ctx, admin, preset.Code, activity.ActivityCategoryInput{NameZH: "读书沙龙", NameEN: "Reading Circle"})
	if err != nil || renamed.Code != preset.Code {
		t.Fatalf("rename changed code: %v, %v", renamed, err)
	}
	managed, err := f.service.ListAdmin(f.ctx, admin, activity.AdminFilter{Category: preset.Code})
	if err != nil || len(managed) != 1 || managed[0].Version != updated.Version || !slices.Equal(managed[0].Categories, in.Categories) {
		t.Fatalf("admin filter after rename: %v, %v", managed, err)
	}
	if _, err := f.service.Publish(f.ctx, admin, created.ID, updated.Version); err != nil {
		t.Fatal(err)
	}
	for _, code := range in.Categories {
		items, err := f.service.ListPublic(f.ctx, "", activity.PublicFilter{Category: code})
		if err != nil || len(items) != 1 || !slices.Equal(items[0].Categories, in.Categories) {
			t.Fatalf("public filter %q: %v, %v", code, items, err)
		}
	}
	if items, err := f.service.ListPublic(f.ctx, "", activity.PublicFilter{Category: "workshop"}); err != nil || len(items) != 0 {
		t.Fatalf("removed category still matched: %v, %v", items, err)
	}
	if _, err := f.service.Register(f.ctx, member, created.ID); err != nil {
		t.Fatal(err)
	}
	pass, err := f.service.GetActivityPass(f.ctx, member, created.ID)
	if err != nil || !slices.Equal(pass.Categories, in.Categories) {
		t.Fatalf("pass categories: %v, %v", pass.Categories, err)
	}
	passport, err := f.service.GetPassport(f.ctx, member)
	if err != nil || len(passport.Items) != 1 || !slices.Equal(passport.Items[0].Categories, in.Categories) {
		t.Fatalf("passport categories: %v, %v", passport.Items, err)
	}
}

func TestActivityCategoryConcurrentNames(t *testing.T) {
	f := setupFixture(t)
	_, first := f.createUser(t, "category-first", true, authorization.ActivityAdmin)
	_, second := f.createUser(t, "category-second", true, authorization.ActivityAdmin)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, token := range []string{first, second} {
		go func() {
			<-start
			_, err := f.service.SaveCategory(f.ctx, token, "", activity.ActivityCategoryInput{NameZH: "读书会", NameEN: "Book Club"})
			results <- err
		}()
	}
	close(start)
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, activity.ErrConflict) || b == nil && errors.Is(a, activity.ErrConflict)) {
		t.Fatalf("concurrent duplicate: %v, %v", a, b)
	}
	page, err := f.service.ListAudit(f.ctx, first, activity.AuditFilter{Operation: "activity.category.created"})
	if err != nil || len(page.Events) != 1 {
		t.Fatalf("category creation audit: %v, %v", page, err)
	}
}
