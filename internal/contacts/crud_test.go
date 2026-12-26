package contacts_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/contacts"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestContactCreateGetUpdateDelete(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := contacts.New(db)

	// اعتبارسنجی ایجاد
	if _, err := svc.Create(ctx, contacts.CreateRequest{Name: "  ", Roles: []string{"customer"}}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("empty name: %v", err)
	}
	if _, err := svc.Create(ctx, contacts.CreateRequest{Name: "x", Type: "alien", Roles: []string{"customer"}}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("bad type: %v", err)
	}
	if _, err := svc.Create(ctx, contacts.CreateRequest{Name: "x"}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("no roles: %v", err)
	}
	if _, err := svc.Create(ctx, contacts.CreateRequest{Name: "x", Roles: []string{"boss"}}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("bad role: %v", err)
	}
	if _, err := svc.Create(ctx, contacts.CreateRequest{Name: "x", Roles: []string{"customer", "customer"}}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("duplicate role: %v", err)
	}

	created, err := svc.Create(ctx, contacts.CreateRequest{
		Name: "  علی رضایی  ", Type: "individual", Roles: []string{"customer", "supplier"},
		Mobile: "09120000000", Phone: "02100000000", NationalID: "0012345678",
		Address: "تهران", Notes: "یادداشت",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Name != "علی رضایی" || created.ID == "" || len(created.Roles) != 2 {
		t.Fatalf("created = %+v", created)
	}

	got, err := svc.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "علی رضایی" || got.Mobile != "09120000000" || got.NationalID != "0012345678" ||
		got.Address != "تهران" || got.Notes != "یادداشت" || len(got.Roles) != 2 {
		t.Fatalf("get = %+v", got)
	}
	if got.Roles[0] != "customer" || got.Roles[1] != "supplier" {
		t.Fatalf("role order (primary first) = %v", got.Roles)
	}

	// ویرایش جزئی: فقط نام و نقش‌ها
	newName := "علی محمدی"
	updated, err := svc.Update(ctx, created.ID, contacts.UpdateRequest{Name: &newName, Roles: []string{"employee"}})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Name != "علی محمدی" || len(updated.Roles) != 1 || updated.Roles[0] != "employee" {
		t.Fatalf("updated = %+v", updated)
	}
	if updated.Mobile != "09120000000" {
		t.Fatalf("untouched field changed: %+v", updated)
	}

	// خطاهای ویرایش
	empty := "  "
	if _, err := svc.Update(ctx, created.ID, contacts.UpdateRequest{Name: &empty}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("empty name update: %v", err)
	}
	badType := "alien"
	if _, err := svc.Update(ctx, created.ID, contacts.UpdateRequest{Type: &badType}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("bad type update: %v", err)
	}
	if _, err := svc.Update(ctx, created.ID, contacts.UpdateRequest{Roles: []string{}}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("empty roles update: %v", err)
	}
	if _, err := svc.Update(ctx, created.ID, contacts.UpdateRequest{Roles: []string{"boss"}}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("bad role update: %v", err)
	}
	if _, err := svc.Update(ctx, "cnt-missing", contacts.UpdateRequest{Name: &newName}); !domainerrors.Is(err, domainerrors.CodeNotFound) {
		t.Fatalf("update missing: %v", err)
	}

	// فهرست با فیلتر نقش
	customerID := testsupport.CreateCustomer(t, db, "مشتری فهرست")
	list, err := svc.List(ctx, "customer")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	found := false
	for _, c := range list {
		if c.ID == customerID {
			found = true
			if len(c.Roles) == 0 || c.Roles[0] != "customer" {
				t.Fatalf("list roles = %v", c.Roles)
			}
		}
		if c.ID == created.ID {
			t.Fatalf("employee-only contact must not appear in customer filter")
		}
	}
	if !found {
		t.Fatal("seeded customer missing from list")
	}

	// حذف = غیرفعال‌سازی؛ اسناد مالی دست‌نخورده
	if err := svc.Delete(ctx, created.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := svc.Get(ctx, created.ID); !domainerrors.Is(err, domainerrors.CodeNotFound) {
		t.Fatalf("get after delete: %v", err)
	}
	if err := svc.Delete(ctx, created.ID); !domainerrors.Is(err, domainerrors.CodeNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}
