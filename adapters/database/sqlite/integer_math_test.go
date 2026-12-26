package sqlite

import (
	"testing"
)

// تابع SQLite baravar_mul_div_floor (پورت P0-0052) باید floor(a*b/c) را با
// حساب صحیح دقیق و بدون سرریز میانی برگرداند تا migrationهای بازسازی مالیات
// هرگز به محاسبهٔ REAL نیفتند.
func TestBaravarMulDivFloorExact(t *testing.T) {
	db, err := NewConnector(t.TempDir() + "/muldiv.db").Connect()
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer db.Close()

	cases := []struct {
		a, b, c  int64
		expected int64
	}{
		{302, 1, 3, 100},
		{299, 2, 3, 199},
		{27, 1, 3, 9},
		{27, 2, 3, 18},
		{100, 0, 7, 0},
		// حاصل‌ضرب میانی از int64 بزرگ‌تر است ولی نتیجه در محدودهٔ int64 جا می‌شود.
		{9_000_000_000_000_000_000, 1_000_000, 1_000_000_000_000_000, 9_000_000_000},
	}
	for _, tc := range cases {
		var got int64
		if err := db.QueryRow(`SELECT baravar_mul_div_floor(?, ?, ?)`, tc.a, tc.b, tc.c).Scan(&got); err != nil {
			t.Fatalf("baravar_mul_div_floor(%d,%d,%d): %v", tc.a, tc.b, tc.c, err)
		}
		if got != tc.expected {
			t.Fatalf("baravar_mul_div_floor(%d,%d,%d) = %d, want %d", tc.a, tc.b, tc.c, got, tc.expected)
		}
	}

	// ورودی نامعتبر باید خطا بدهد (نه نتیجهٔ تقریبی).
	if _, err := db.Exec(`SELECT baravar_mul_div_floor(1, 2, 0)`); err == nil {
		t.Fatal("division by zero must fail")
	}
	if _, err := db.Exec(`SELECT baravar_mul_div_floor(-1, 2, 3)`); err == nil {
		t.Fatal("negative argument must fail")
	}
}
