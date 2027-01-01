// Package backup — پشتیبان‌گیری و بازیابی پایگاه‌داده
//
// قواعد (RUNBOOK بخش سوم):
//   - پشتیبان با SQLite Backup API گرفته می‌شود، نه کپی ساده فایل
//     (در این پیاده‌سازی VACUUM INTO که همان اسنپ‌شات اتمیک است)
//   - نام‌گذاری baravar_backup_YYYYMMDD_HHMMSS.db
//   - متاداده در فایل کنار آن (.json): نسخه، تاریخ، حجم، تعداد Migration
//   - نگهداری حداقل ۷ نسخه اخیر
package backup

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
)

// Info متاداده یک پشتیبان
type Info struct {
	Path         string `json:"path"`
	CreatedAt    string `json:"createdAt"`
	SizeBytes    int64  `json:"sizeBytes"`
	Migrations   int    `json:"migrations"`
	AppVersion   string `json:"appVersion,omitempty"`
	IntegrityOK  bool   `json:"integrityOk"`
	SchemaDigest string `json:"schemaDigest,omitempty"`
}

// Service سرویس پشتیبان‌گیری
type Service struct {
	db      *sql.DB
	version string
}

// New ایجاد سرویس
func New(db *sql.DB, appVersion string) *Service {
	return &Service{db: db, version: appVersion}
}

// DefaultDir پوشه پیش‌فرض پشتیبان‌ها
func DefaultDir() string { return "backups" }

// DefaultName نام فایل پشتیبان بر اساس زمان
func DefaultName(t time.Time) string {
	return fmt.Sprintf("baravar_backup_%s.db", t.Format("20060102_150405"))
}

// Create پشتیبان اتمیک می‌سازد و متاداده را کنار آن می‌نویسد.
func (s *Service) Create(ctx context.Context, dir, name string) (Info, error) {
	if dir == "" {
		dir = DefaultDir()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Info{}, fmt.Errorf("cannot create backup directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return Info{}, fmt.Errorf("cannot restrict backup directory permissions: %w", err)
	}
	if name == "" {
		name = DefaultName(time.Now())
	}
	if !strings.HasSuffix(name, ".db") {
		name += ".db"
	}
	path := filepath.Join(dir, name)

	// نام بر اساس ثانیه است؛ دو پشتیبان در یک ثانیه نباید به هم بخورند.
	// نام موجود بازنویسی نمی‌شود؛ پسوند شماره اضافه می‌شود.
	base := strings.TrimSuffix(path, ".db")
	for i := 1; ; i++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			break
		}
		path = fmt.Sprintf("%s-%d.db", base, i)
	}

	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		return Info{}, fmt.Errorf("cannot create backup: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = os.Remove(path)
		return Info{}, fmt.Errorf("cannot restrict backup file permissions: %w", err)
	}

	info, err := inspectFile(path)
	if err != nil {
		// فایل نیم‌ساخته نباید به‌عنوان پشتیبان قابل استفاده باقی بماند
		_ = os.Remove(path)
		return Info{}, err
	}
	// پشتیبان ناسالم موفق تلقی نمی‌شود؛ inspectFile ممکن است بدون خطای SQL
	// فقط IntegrityOK=false برگرداند (خروجی integrity_check غیر از «ok»).
	if !info.IntegrityOK {
		_ = os.Remove(path)
		return Info{}, fmt.Errorf("backup integrity check failed for %s: file is not a healthy SQLite database", path)
	}
	if err := writeMetadata(path, info); err != nil {
		return Info{}, err
	}
	return info, nil
}

// inspectFile فایل پشتیبان را باز می‌کند، سلامت و تعداد Migration را می‌خواند.
func inspectFile(path string) (Info, error) {
	st, err := os.Stat(path)
	if err != nil {
		return Info{}, fmt.Errorf("cannot stat backup: %w", err)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return Info{}, fmt.Errorf("cannot open backup: %w", err)
	}
	defer db.Close()

	var integrity string
	if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return Info{}, fmt.Errorf("cannot run integrity check: %w", err)
	}
	var migrations int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&migrations); err != nil {
		return Info{}, fmt.Errorf("cannot count migrations in backup: %w", err)
	}
	return Info{
		Path:        path,
		CreatedAt:   time.Now().UTC().Format(time.RFC3339),
		SizeBytes:   st.Size(),
		Migrations:  migrations,
		IntegrityOK: strings.EqualFold(integrity, "ok"),
	}, nil
}

func writeMetadata(path string, info Info) error {
	payload, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return fmt.Errorf("cannot encode metadata: %w", err)
	}
	if err := os.WriteFile(strings.TrimSuffix(path, ".db")+".json", payload, 0o600); err != nil {
		return fmt.Errorf("cannot write metadata: %w", err)
	}
	return nil
}

// List پشتیبان‌های موجود در پوشه را از جدید به قدیم برمی‌گرداند.
func (s *Service) List(dir string) ([]Info, error) {
	if dir == "" {
		dir = DefaultDir()
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []Info{}, nil
		}
		return nil, fmt.Errorf("cannot read backup directory: %w", err)
	}
	type candidate struct {
		path string
		mod  time.Time
		size int64
	}
	cands := []candidate{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".db") {
			continue
		}
		st, err := e.Info()
		if err != nil {
			continue
		}
		cands = append(cands, candidate{
			path: filepath.Join(dir, e.Name()), mod: st.ModTime(), size: st.Size(),
		})
	}
	// جدیدترین‌ها اول؛ فقط چند فایل اخیر بازرسی می‌شوند تا فهرست با انبوه
	// پشتیبان‌های قدیمی کند نشود (بازرسی هر فایل یک اتصال SQLite است).
	sort.Slice(cands, func(i, j int) bool { return cands[i].mod.After(cands[j].mod) })

	out := make([]Info, 0, len(cands))
	for i, c := range cands {
		info := Info{Path: c.path}
		if i < 10 {
			if got, err := inspectFile(c.path); err == nil {
				info = got
				info.Path = c.path
			} else {
				info.IntegrityOK = false
			}
		} else if meta, err := readSidecar(c.path); err == nil {
			info.Migrations = meta.Migrations
			info.IntegrityOK = meta.IntegrityOK
			info.AppVersion = meta.AppVersion
		}
		info.CreatedAt = c.mod.UTC().Format(time.RFC3339)
		info.SizeBytes = c.size
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out, nil
}

// Prune همه پشتیبان‌ها به‌جز keep نسخه اخیر را حذف می‌کند.
func (s *Service) Prune(dir string, keep int) (int, error) {
	if keep <= 0 {
		keep = 7
	}
	list, err := s.List(dir)
	if err != nil {
		return 0, err
	}
	removed := 0
	for i, info := range list {
		if i < keep {
			continue
		}
		if err := os.Remove(info.Path); err != nil {
			return removed, fmt.Errorf("cannot remove old backup: %w", err)
		}
		_ = os.Remove(strings.TrimSuffix(info.Path, ".db") + ".json")
		removed++
	}
	return removed, nil
}

// CreateSafety از وضعیت فعلی پایگاه‌داده یک پشتیبان احتیاطی می‌سازد.
// باید پیش از بستن اتصال و جایگزینی فایل اجرا شود.
func (s *Service) CreateSafety(ctx context.Context, dbPath string) (string, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return "", nil // پایگاه‌داده‌ای وجود ندارد؛ چیزی برای احتیاط نیست
	}
	safety := filepath.Join(filepath.Dir(dbPath),
		"baravar_pre_restore_"+time.Now().Format("20060102_150405")+".db")
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, safety); err != nil {
		return "", fmt.Errorf("cannot create safety backup: %w", err)
	}
	if err := os.Chmod(safety, 0o600); err != nil {
		_ = os.Remove(safety)
		return "", fmt.Errorf("cannot restrict safety backup permissions: %w", err)
	}
	return safety, nil
}

// Replace فایل پشتیبان را جایگزین فایل پایگاه‌داده می‌کند.
// هیچ اتصال بازی نباید به پایگاه‌داده جاری وجود داشته باشد (فایل‌های WAL
// قدیمی حذف می‌شوند و قفل باز مانده باعث SQLITE_BUSY می‌شود).
// سخت‌سازی P0-03: مسیرهای ورودی نباید Symlink باشند، فایل موقت با نام
// تصادفی و ایجاد انحصاری ساخته می‌شود و پس از Rename پوشهٔ مقصد fsync
// می‌شود تا تغییر نام در برابر قطع برق پایدار بماند.
func Replace(backupPath, dbPath string) (Info, error) {
	if backupPath == "" || dbPath == "" {
		return Info{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"مسیر پشتیبان و پایگاه‌داده الزامی است")
	}
	// مسیرهای ورودی نباید پیوند نمادین باشند (P0-03)؛ Lstat پیوند را دنبال
	// نمی‌کند و دست‌کاری مسیر پیش از هر خواندن/نوشتن رد می‌شود.
	for _, p := range []struct{ label, path string }{
		{"پشتیبان", backupPath},
		{"پایگاه‌داده", dbPath},
	} {
		if st, err := os.Lstat(p.path); err == nil && st.Mode()&os.ModeSymlink != 0 {
			return Info{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"مسیر "+p.label+" نباید پیوند نمادین باشد", p.path)
		}
	}

	info, err := inspectFile(backupPath)
	if err != nil {
		return Info{}, err
	}
	if !info.IntegrityOK {
		return Info{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"فایل پشتیبان سالم نیست", backupPath)
	}

	// اگر برنامه در حال اجراست، جایگزینی فایل پایگاه‌داده آن را خراب می‌کند
	// (WAL باز و نوشتن هم‌زمان). با گرفتن قفل انحصاری، اجرای هم‌زمان تشخیص
	// داده می‌شود و بازیابی متوقف می‌شود.
	if err := ensureNotInUse(dbPath); err != nil {
		return Info{}, err
	}

	// کپی جریانی به فایل موقت و سپس Rename اتمیک؛ اگر برق/فرآیند وسط کار
	// قطع شود، فایل اصلی دست‌نخورده می‌ماند و حافظه هم اشغال نمی‌شود.
	// نام تصادفی + O_EXCL: پیش‌کاشتن مسیر ثابت یا تداخل دو بازیابی هم‌زمان
	// ممکن نیست؛ فایل موقت همیشه تازه ساخته می‌شود.
	tmpPath := dbPath + ".restore." + randomHex(8) + ".tmp"
	if err := copyFileStreaming(backupPath, tmpPath); err != nil {
		removeRestoreTemp(tmpPath)
		return Info{}, err
	}
	copiedInfo, err := inspectFile(tmpPath)
	if err != nil || !copiedInfo.IntegrityOK {
		removeRestoreTemp(tmpPath)
		if err != nil {
			return Info{}, fmt.Errorf("copied restore image failed validation: %w", err)
		}
		return Info{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"نسخهٔ موقت بازیابی سالم نیست", tmpPath)
	}
	if err := os.Rename(tmpPath, dbPath); err != nil {
		removeRestoreTemp(tmpPath)
		return Info{}, fmt.Errorf("cannot replace database file: %w", err)
	}
	// بازرسی نسخهٔ موقت فایل‌های جانبی .tmp-wal/.tmp-shm ساخته است (SQLite
	// در حالت WAL حتی با mode=ro آن‌ها را می‌سازد)؛ پس از Rename یتیم می‌مانند
	// و باید پاک شوند — کشف‌شده با آزمون ماتریس خرابی P0-03.
	removeRestoreTemp(tmpPath)
	// دوام Rename در برابر قطع برق: پوشهٔ حاوی فایل sync می‌شود (P0-03).
	// ویندوز sync پوشه را پشتیبانی نمی‌کند؛ همان‌جا بی‌اثر گذاشته می‌شود
	// (قید مستند permissions/sync در سند اجرای P0).
	if err := syncDir(filepath.Dir(dbPath)); err != nil && runtime.GOOS != "windows" {
		return Info{}, fmt.Errorf("cannot fsync database directory after restore: %w", err)
	}
	// فایل‌های جانبی WAL/SHM متعلق به پایگاه‌داده قبلی‌اند
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Remove(dbPath + suffix)
	}
	return info, nil
}

// removeRestoreTemp فایل موقت بازیابی و فایل‌های جانبی‌اش را پاک می‌کند.
func removeRestoreTemp(tmpPath string) {
	_ = os.Remove(tmpPath)
	_ = os.Remove(tmpPath + "-wal")
	_ = os.Remove(tmpPath + "-shm")
}

// randomHex رشتهٔ تصادفی hex برای نام فایل موقت بازیابی می‌سازد.
func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand عملاً شکست نمی‌خورد؛ در حالت نادر، زمان کافی است چون
		// مسیر بلافاصله با O_EXCL ساخته می‌شود و تداخل مقدور نیست.
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// syncDir پوشه را fsync می‌کند تا تغییر نام روی دیسک پایدار شود.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// copyFileStreaming فایل را بدون بارگذاری کامل در حافظه کپی و sync می‌کند.
func copyFileStreaming(srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("cannot open backup file: %w", err)
	}
	defer src.Close()

	// O_EXCL: فایل موقت باید تازه ساخته شود؛ نشست روی مسیر موجود رد می‌شود.
	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("cannot create temporary database file: %w", err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return fmt.Errorf("cannot copy backup file: %w", err)
	}
	if err := dst.Sync(); err != nil {
		dst.Close()
		return fmt.Errorf("cannot sync temporary database file: %w", err)
	}
	if err := dst.Close(); err != nil {
		return fmt.Errorf("cannot close temporary database file: %w", err)
	}
	return nil
}

// ensureNotInUse بررسی می‌کند که هیچ اتصال دیگری به پایگاه‌داده باز نیست.
// در حالت WAL، BEGIN IMMEDIATE با اتصال بی‌کار تداخل نمی‌کند؛ بنابراین
// locking_mode=EXCLUSIVE گرفته می‌شود که بدون بسته بودن همه اتصال‌ها
// با SQLITE_BUSY شکست می‌خورد.
func ensureNotInUse(dbPath string) error {
	if _, err := os.Stat(dbPath); err != nil {
		return nil // فایلی نیست؛ جایگزینی بی‌خطر است
	}
	db, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=busy_timeout(0)")
	if err != nil {
		return fmt.Errorf("cannot open database for lock check: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("cannot acquire connection: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `PRAGMA locking_mode = EXCLUSIVE`); err != nil {
		return fmt.Errorf("cannot set exclusive locking: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `BEGIN EXCLUSIVE`); err != nil {
		_, _ = conn.ExecContext(ctx, `PRAGMA locking_mode = NORMAL`)
		return domainerrors.New(domainerrors.CodeConflict,
			"پایگاه‌داده در حال استفاده است؛ ابتدا برنامه (serve) را ببندید و سپس بازیابی کنید")
	}
	_, _ = conn.ExecContext(ctx, `ROLLBACK`)
	_, _ = conn.ExecContext(ctx, `PRAGMA locking_mode = NORMAL`)
	return nil
}

// Restore پشتیبان را جایگزین پایگاه‌داده جاری می‌کند (برای مصرف API).
// در CLI از CreateSafety + Replace استفاده می‌شود تا اتصال پیش از جایگزینی
// بسته شود.
func (s *Service) Restore(ctx context.Context, backupPath, dbPath string) (Info, error) {
	if _, err := s.CreateSafety(ctx, dbPath); err != nil {
		return Info{}, err
	}
	return Replace(backupPath, dbPath)
}

// readSidecar متادادهٔ کنار فایل پشتیبان را می‌خواند (بدون بازکردن پایگاه‌داده).
func readSidecar(path string) (Info, error) {
	raw, err := os.ReadFile(strings.TrimSuffix(path, ".db") + ".json")
	if err != nil {
		return Info{}, err
	}
	var info Info
	if err := json.Unmarshal(raw, &info); err != nil {
		return Info{}, err
	}
	return info, nil
}
