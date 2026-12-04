package review

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-061: همه Triggerها باید روی دیتابیس تازه کامپایل شوند.
// SQLite برنامه Trigger را تا اولین استفاده کامپایل نمی‌کند؛ خطای ستون
// ناموجود (مثل 0027 که document_status را در purchases فرض کرده بود) فقط
// هنگام اجرا آشکار می‌شد. این آزمون با یک UPDATE بی‌اثر، همه Triggerها را
// وادار به کامپایل می‌کند.
func TestAllTriggersCompile(t *testing.T) {
	db := testsupport.OpenDB(t)

	rows, err := db.Query(`SELECT name, tbl_name FROM sqlite_master WHERE type = 'trigger' ORDER BY name`)
	if err != nil {
		t.Fatalf("cannot list triggers: %v", err)
	}
	type trigger struct{ name, table string }
	var triggers []trigger
	for rows.Next() {
		var tr trigger
		if err := rows.Scan(&tr.name, &tr.table); err != nil {
			t.Fatalf("cannot scan trigger: %v", err)
		}
		triggers = append(triggers, tr)
	}
	rows.Close()
	if len(triggers) == 0 {
		t.Fatal("no triggers found — migrations did not create them")
	}

	for _, tr := range triggers {
		if err := compileTriggersOnTable(db, tr.table); err != nil {
			t.Fatalf("trigger %s on %s does not compile: %v", tr.name, tr.table, err)
		}
	}
	t.Logf("compiled %d triggers successfully", len(triggers))
}

// compileTriggersOnTable با یک UPDATE بی‌اثر، Triggerهای جدول را کامپایل می‌کند.
func compileTriggersOnTable(db *sql.DB, table string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(fmt.Sprintf(`UPDATE %q SET rowid = rowid WHERE 0`, table))
	return err
}
