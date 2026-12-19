// Package backup — محدودسازی مجوز فایل‌ها و پوشه‌های داده و پشتیبان (P0.3)
//
// قواعد:
//   - پوشه‌های داده و پشتیبان فقط برای مالک قابل دسترسی‌اند (0700).
//   - فایل پایگاه‌داده، پشتیبان، متاداده و فایل موقت بازیابی فقط برای مالک
//     خواندنی/نوشتنی‌اند (0600).
//   - مجوزها بدون دنبال‌کردن پیوند نمادین اعمال می‌شوند؛ اگر مسیر پیوند باشد
//     خطا برمی‌گردد و فایل مقصد دست‌نخورده می‌ماند.
//   - این محدودسازی جای رمزنگاری دادهٔ در حال سکون را نمی‌گیرد.
package backup

import (
	"fmt"
	"os"
	"path/filepath"
)

const (
	// DirMode مجوز پوشه‌های داده و پشتیبان
	DirMode os.FileMode = 0o700
	// FileMode مجوز فایل‌های حساس (پایگاه‌داده، پشتیبان، متاداده، موقت)
	FileMode os.FileMode = 0o600
)

// EnsurePrivateDir پوشه را می‌سازد و در صورت وجود، مجوز آن را به 0700 محدود
// می‌کند. پیوند نمادین پذیرفته نمی‌شود.
func EnsurePrivateDir(dir string) error {
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, DirMode); err != nil {
		return fmt.Errorf("cannot create directory %s: %w", dir, err)
	}
	st, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("cannot stat directory %s: %w", dir, err)
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("directory %s must not be a symbolic link", dir)
	}
	if !st.IsDir() {
		return fmt.Errorf("path %s is not a directory", dir)
	}
	if st.Mode().Perm() != DirMode {
		if err := os.Chmod(dir, DirMode); err != nil {
			// پوشه‌ای مثل /tmp یا مسیر مشترک ممکن است مالک ما نباشد؛ محدودسازی
			// بهترین‌تلاش است و نباید استفاده از --db در چنین مسیری را بشکند.
			if !os.IsPermission(err) {
				return fmt.Errorf("cannot restrict directory %s: %w", dir, err)
			}
		}
	}
	return nil
}

// TightenFile مجوز فایل موجود را به 0600 محدود می‌کند. پیوند نمادین دنبال
// نمی‌شود و خطا برمی‌گرداند تا مقصد بیرون از پوشهٔ داده تغییر نکند.
func TightenFile(path string) error {
	st, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("cannot stat file %s: %w", path, err)
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to change permissions of symbolic link %s", path)
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("refusing to change permissions of non-regular file %s", path)
	}
	if st.Mode().Perm() != FileMode {
		if err := os.Chmod(path, FileMode); err != nil {
			return fmt.Errorf("cannot restrict file %s: %w", path, err)
		}
	}
	return nil
}

// RejectSymlink مسیر را بدون دنبال‌کردن پیوند بررسی می‌کند و اگر پیوند باشد
// خطا می‌دهد. مسیر ناموجود مجاز است.
func RejectSymlink(path string) error {
	st, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("cannot stat %s: %w", path, err)
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("path %s must not be a symbolic link", path)
	}
	return nil
}

// syncDir تغییر نام فایل را روی دیسک تثبیت می‌کند (در سیستم‌هایی که پشتیبانی
// می‌شود؛ خطای پشتیبانی‌نشدن نادیده گرفته می‌شود).
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	defer d.Close()
	_ = d.Sync()
}

// tightenDatabaseFiles مجوز فایل اصلی و فایل‌های جانبی WAL/SHM را محدود می‌کند.
func tightenDatabaseFiles(dbPath string) error {
	for _, p := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		if err := TightenFile(p); err != nil {
			return err
		}
	}
	return nil
}

// dataDirOf پوشهٔ والد یک مسیر فایل را برمی‌گرداند.
func dataDirOf(path string) string {
	dir := filepath.Dir(path)
	if dir == "." {
		return ""
	}
	return dir
}
