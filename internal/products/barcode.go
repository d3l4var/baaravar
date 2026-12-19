package products

import (
	"strings"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
)

// Normalize بارکد را برای ذخیره و جست‌وجو یکسان‌سازی می‌کند.
func Normalize(barcode string) string {
	// بارکدخوان USB در حالت HID کیبورد سیستم را تایپ می‌کند؛ اگر چیدمان کیبورد
	// فارسی باشد، ارقام به ۰–۹ فارسی یا ٠–٩ عربی تبدیل می‌شوند. همچنین برخی
	// اسکنرها/چسب‌ها نویسه‌های نامرئی جهت‌نما دارند. همه به شکل کانونی ASCII
	// برمی‌گردند تا جست‌وجوی بارکد مستقل از چیدمان کیبورد کار کند.
	var b strings.Builder
	for _, r := range strings.TrimSpace(barcode) {
		switch {
		case r >= '۰' && r <= '۹':
			b.WriteRune('0' + (r - '۰'))
		case r >= '٠' && r <= '٩':
			b.WriteRune('0' + (r - '٠'))
		case r == '\u200c' || r == '\u200e' || r == '\u200f' || r == '\ufeff' || r == '\u00a0':
			continue
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// Validate صحت فرمت بارکد را بر اساس نوع آن بررسی می‌کند.
//
// پشتیبانی نسخه اول (PRD §6): EAN-13، EAN-8، UPC-A و Code 128.
// بارکد ترازو (وزن/قیمت تعبیه‌شده) خارج از محدوده نسخه اول است.
func Validate(barcode, barcodeType string) error {
	b := Normalize(barcode)
	if b == "" {
		return domainerrors.New(domainerrors.CodeValidationFailed, "بارکد نمی‌تواند خالی باشد")
	}
	switch barcodeType {
	case "ean13":
		if err := checkDigits(b, 13); err != nil {
			return err
		}
		if !validCheckDigit(b) {
			return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"رقم کنترل بارکد EAN-13 معتبر نیست", b)
		}
	case "ean8":
		if err := checkDigits(b, 8); err != nil {
			return err
		}
		if !validCheckDigit(b) {
			return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"رقم کنترل بارکد EAN-8 معتبر نیست", b)
		}
	case "upc":
		if err := checkDigits(b, 12); err != nil {
			return err
		}
		if !validCheckDigit(b) {
			return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"رقم کنترل بارکد UPC معتبر نیست", b)
		}
	case "code128":
		if len(b) > 48 {
			return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"طول بارکد Code 128 بیش از حد مجاز است", b)
		}
		for _, r := range b {
			if r < 32 || r > 126 {
				return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
					"بارکد Code 128 فقط کاراکترهای قابل چاپ ASCII را می‌پذیرد", b)
			}
		}
	case "internal":
		// بارکد داخلی: هر رشته غیرخالی؛ فقط یکتایی آن کنترل می‌شود.
	default:
		return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"نوع بارکد پشتیبانی نمی‌شود", barcodeType)
	}
	return nil
}

func checkDigits(b string, want int) error {
	if len(b) != want {
		return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"طول بارکد با نوع آن هم‌خوانی ندارد", b)
	}
	for _, r := range b {
		if r < '0' || r > '9' {
			return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"بارکد عددی باید فقط رقم باشد", b)
		}
	}
	return nil
}

// validCheckDigit رقم کنترل EAN/UPC را با الگوریتم استاندارد (وزن ۳ و ۱) بررسی می‌کند.
func validCheckDigit(b string) bool {
	sum := 0
	// از راست به چپ: رقم آخر رقم کنترل است؛ وزن‌ها ۳،۱،۳،۱...
	for i := len(b) - 2; i >= 0; i-- {
		d := int(b[i] - '0')
		if (len(b)-1-i)%2 == 1 {
			sum += d * 3
		} else {
			sum += d
		}
	}
	expected := (10 - sum%10) % 10
	return int(b[len(b)-1]-'0') == expected
}

// isUniqueViolation تشخیص خطای نقض یکتایی SQLite بدون وابستگی به متن کامل خطا.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") ||
		strings.Contains(msg, "constraint failed: UNIQUE")
}
