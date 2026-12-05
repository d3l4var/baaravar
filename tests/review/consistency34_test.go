package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/contacts"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-099: ویرایش و حذف طرف حساب؛ نقش‌ها جایگزین می‌شوند و اسناد گذشته
// دست‌نخورده می‌مانند (حذف = غیرفعال‌سازی).
func TestContactUpdateAndDelete(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := contacts.New(db)

	c, err := svc.Create(ctx, contacts.CreateRequest{
		Name: "مشتری ویرایشی", Type: "individual", Roles: []string{"customer"},
		Mobile: "09120000000",
	})
	if err != nil {
		t.Fatalf("cannot create contact: %v", err)
	}

	name := "مشتری ویرایش‌شده"
	mobile := "09351111111"
	addr := "تهران، خیابان آزمون"
	roles := []string{"customer", "supplier"}
	got, err := svc.Update(ctx, c.ID, contacts.UpdateRequest{
		Name: &name, Mobile: &mobile, Address: &addr, Roles: roles,
	})
	if err != nil {
		t.Fatalf("cannot update contact: %v", err)
	}
	if got.Name != name || got.Mobile != mobile || got.Address != addr {
		t.Fatalf("update not applied: %+v", got)
	}
	if len(got.Roles) != 2 {
		t.Fatalf("roles must be replaced with 2 roles, got %v", got.Roles)
	}

	// نقش خالی رد می‌شود
	if _, err := svc.Update(ctx, c.ID, contacts.UpdateRequest{Roles: []string{}}); err == nil {
		t.Fatal("empty roles must be rejected")
	}
	// نقش نامعتبر رد می‌شود
	if _, err := svc.Update(ctx, c.ID, contacts.UpdateRequest{Roles: []string{"boss"}}); err == nil {
		t.Fatal("invalid role must be rejected")
	}

	// فهرست با نقش جدید
	list, err := svc.List(ctx, "supplier")
	if err != nil {
		t.Fatalf("cannot list suppliers: %v", err)
	}
	found := false
	for _, x := range list {
		if x.ID == c.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("updated contact must appear in supplier list")
	}

	// حذف = غیرفعال‌سازی و ناپدیدشدن از فهرست
	if err := svc.Delete(ctx, c.ID); err != nil {
		t.Fatalf("cannot delete contact: %v", err)
	}
	list, err = svc.List(ctx, "")
	if err != nil {
		t.Fatalf("cannot list contacts: %v", err)
	}
	for _, x := range list {
		if x.ID == c.ID {
			t.Fatal("deleted contact must not appear in list")
		}
	}
	// حذف دوباره خطای not found
	if err := svc.Delete(ctx, c.ID); err == nil {
		t.Fatal("deleting twice must fail")
	}
}
