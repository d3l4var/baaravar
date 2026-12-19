# راستی‌آزمایی پشتیبان‌گیری، بازیابی و ارتقای نسخه — بارآور

| فیلد | مقدار |
|------|--------|
| شناسه | DOC-RESTORE-001 |
| تاریخ | ۲۰۲۶-۱۲-۱۹ |
| شاخه | `fix/p0-financial-integrity` |

هدف: اطمینان از اینکه مسیر «پشتیبان → بازیابی → ارتقا» مستقل از محیط توسعه کار می‌کند و دادهٔ مالی در هیچ مرحله‌ای گم یا خراب نمی‌شود.

## آزمون‌های موجود و افزوده‌شده

| آزمون | پوشش |
|-------|------|
| `internal/backup/TestCreateWritesSnapshotAndMetadata` | ساخت پشتیبان با `VACUUM INTO`، متاداده و بررسی سلامت |
| `internal/backup/TestPruneKeepsNewest` | نگه‌داشتن N نسخهٔ آخر و حذف قدیمی‌ها |
| `internal/backup/TestReplaceRestoresData` | جایگزینی پایگاه‌داده از پشتیبان |
| `internal/backup/TestReplaceRejectsCorruptBackup` | رد پشتیبان خراب |
| `internal/backup/TestFreshBackupPermissions` / `TestConnectorDataDirPermissions` / `TestReplacePreservesRestrictiveModes` | مجوز ۰۶۰۰/۰۷۰۰ فایل‌ها و پوشهٔ داده |
| `internal/backup/TestFailedRestoreLeavesPreviousDatabase` | شکست بازیابی، پایگاه‌دادهٔ قبلی را دست‌نخورده می‌گذارد |
| `internal/backup/TestReplaceRejectsSymlinks` | رد پیوند نمادین در مسیر پشتیبان/پایگاه‌داده |
| `internal/backup/TestSchedulerRunOnceCreatesAndPrunes` | زمان‌بند پشتیبان‌گیری خودکار |
| `tests/upgrade/TestUpgradeFromOlderMigrationStates` | ارتقا از طرح‌های قدیمی (۲۲، ۳۰، ۳۸، ۴۱) بدون از دست رفتن دورهٔ تاریخی |
| `tests/upgrade/TestBackupRestoreRoundTripPreservesSnapshot` (جدید) | پشتیبان → تغییر داده → بازیابی روی مسیر جدید: فقط دادهٔ لحظهٔ پشتیبان برمی‌گردد، دفتر متوازن، سود و زیان درست، `integrity_check` سالم |
| `tests/upgrade/TestRestoreOlderBackupThenUpgrade` (جدید) | پشتیبان از طرح قدیمی (Migration 44) → بازیابی → ارتقا به طرح فعلی: فروش/مطالبهٔ قدیمی حفظ، ستون‌های `journal_lines.financial_date` و `source_event_type` پر، گزارش‌ها درست |
| `tests/upgrade/TestUpgradeRejectsDatabaseFromNewerVersion` (جدید) | پایگاه‌دادهٔ ساخته‌شده با نسخهٔ جدیدتر برنامه به‌جای اجرای خاموش، با خطای صریح رد می‌شود |

## اصلاح محصول در این دور

- **رد پایگاه‌دادهٔ نسخهٔ جدیدتر:** پیش‌تر `Migrator.Up` ردیف‌های `schema_migrations` با شمارهٔ بزرگ‌تر از فایل‌های موجود را نادیده می‌گرفت و نسخهٔ قدیمی برنامه روی طرح جدید اجرا می‌شد. اکنون اگر پایگاه‌داده Migration ناشناخته داشته باشد، ارتقا با پیام «created by a newer version of baravar» متوقف می‌شود. مسیر بازیابی CLI هم پس از `Replace` همان `Up` را اجرا می‌کند، پس پشتیبان نسخهٔ جدیدتر روی نسخهٔ قدیمی امن رد می‌شود.

## مسیر عملیاتی تأییدشده

1. پشتیبان‌گیری: `baravar backup` یا زمان‌بند خودکار → فایل `.db` با مجوز ۰۶۰۰ و متادادهٔ `.json` (تعداد Migration، نتیجهٔ `integrity_check`).
2. بازیابی: `baravar restore --input <file>` → پشتیبان احتیاطی خودکار از وضعیت فعلی → جایگزینی اتمیک (فایل موقت + Rename + حذف WAL/SHM قدیمی) → اجرای Migrationهای جدید → `health-check`.
3. ارتقا: `baravar migrate up` روی پایگاه‌دادهٔ قدیمی؛ Migrationها ترتیبی و هرکدام در تراکنش اجرا می‌شوند و checksum تغییرناپذیری دارند.
