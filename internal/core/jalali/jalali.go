// Package jalali — تبدیل تاریخ میلادی به جلالی در سمت سرور
//
// برای گروه‌بندی گزارش‌ها بر اساس ماه شمسی لازم است؛ ذخیره‌سازی همیشه میلادی
// است (ADR-005) و این بسته فقط برای برچسب‌گذاری گزارش استفاده می‌شود.
// الگوریتم همان jalaali-js است که سمت رابط کاربری هم استفاده می‌شود؛ آزمون
// رفت‌وبرگشت تضمین می‌کند دو پیاده‌سازی هم‌خوان بمانند.
package jalali

import "fmt"

var breaks = []int{
	-61, 9, 38, 199, 426, 686, 756, 818, 1111, 1181, 1210, 1635, 2060, 2097,
	2192, 2262, 2324, 2394, 2456, 3178,
}

// div تقسیم به سمت صفر (مطابق jalaali-js، نه floor).
func div(a, b int) int { return a / b }

func mod(a, b int) int { return a - div(a, b)*b }

type cal struct {
	leap  int
	gy    int
	march int
}

func jalCal(jy int) (cal, error) {
	bl := len(breaks)
	gy := jy + 621
	leapJ := -14
	jp := breaks[0]
	if jy < jp || jy >= breaks[bl-1] {
		return cal{}, fmt.Errorf("jalali: year %d out of range", jy)
	}
	jump := 0
	for i := 1; i < bl; i++ {
		jm := breaks[i]
		jump = jm - jp
		if jy < jm {
			break
		}
		leapJ = leapJ + div(jump, 33)*8 + div(mod(jump, 33), 4)
		jp = jm
	}
	n := jy - jp
	leapJ = leapJ + div(n, 33)*8 + div(mod(n, 33)+3, 4)
	if mod(jump, 33) == 4 && jump-n == 4 {
		leapJ++
	}
	leapG := div(gy, 4) - div((div(gy, 100)+1)*3, 4) - 150
	march := 20 + leapJ - leapG
	if jump-n < 6 {
		n = n - jump + div(jump+4, 33)*33
	}
	leap := mod(mod(n+1, 33)-1, 4)
	if leap == -1 {
		leap = 4
	}
	return cal{leap: leap, gy: gy, march: march}, nil
}

func g2d(gy, gm, gd int) int {
	d := div((gy+div(gm-8, 6)+100100)*1461, 4) +
		div(153*mod(gm+9, 12)+2, 5) + gd - 34840408
	return d - div(div(gy+100100+div(gm-8, 6), 100)*3, 4) + 752
}

func d2g(jdn int) (gy, gm, gd int) {
	j := 4*jdn + 139361631
	j = j + div(div(4*jdn+183187720, 146097)*3, 4)*4 - 3908
	i := div(mod(j, 1461), 4)*5 + 308
	gd = div(mod(i, 153), 5) + 1
	gm = mod(div(i, 153), 12) + 1
	gy = div(j, 1461) - 100100 + div(8-gm, 6)
	return
}

func d2j(jdn int) (jy, jm, jd int, err error) {
	gy, _, _ := d2g(jdn)
	jy = gy - 621
	r, err := jalCal(jy)
	if err != nil {
		return 0, 0, 0, err
	}
	jdn1f := g2d(gy, 3, r.march)
	k := jdn - jdn1f
	if k >= 0 {
		if k <= 185 {
			return jy, 1 + div(k, 31), mod(k, 31) + 1, nil
		}
		k -= 186
	} else {
		jy--
		k += 179
		if r.leap == 1 {
			k++
		}
	}
	return jy, 7 + div(k, 30), mod(k, 30) + 1, nil
}

// FromGregorian تاریخ میلادی YYYY-MM-DD را به اجزای جلالی تبدیل می‌کند.
func FromGregorian(iso string) (year, month, day int, err error) {
	var gy, gm, gd int
	if _, err := fmt.Sscanf(iso, "%d-%d-%d", &gy, &gm, &gd); err != nil {
		return 0, 0, 0, fmt.Errorf("jalali: invalid date %q: %w", iso, err)
	}
	if gm < 1 || gm > 12 || gd < 1 || gd > 31 {
		return 0, 0, 0, fmt.Errorf("jalali: invalid date %q", iso)
	}
	// اعتبارسنجی تعداد روز ماه میلادی (مثلاً ۳۱ فوریه نامعتبر است).
	if gd > gregorianDaysIn(gy, gm) {
		return 0, 0, 0, fmt.Errorf("jalali: invalid date %q", iso)
	}
	return d2j(g2d(gy, gm, gd))
}

// MonthKey کلید ماه شمسی برای گروه‌بندی گزارش: «۱۴۰۵/۰۹» (با ارقام لاتین).
func MonthKey(iso string) (string, error) {
	y, m, _, err := FromGregorian(iso)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%04d/%02d", y, m), nil
}

// MonthLabel برچسب نمایشی ماه شمسی: «آذر ۱۴۰۵».
func MonthLabel(iso string) (string, error) {
	y, m, _, err := FromGregorian(iso)
	if err != nil {
		return "", err
	}
	names := []string{
		"فروردین", "اردیبهشت", "خرداد", "تیر", "مرداد", "شهریور",
		"مهر", "آبان", "آذر", "دی", "بهمن", "اسفند",
	}
	if m < 1 || m > 12 {
		return "", fmt.Errorf("jalali: invalid month %d", m)
	}
	return fmt.Sprintf("%s %d", names[m-1], y), nil
}

// IsLeapYear reports whether the Jalali year contains 30 Esfand.
// در jalaali-js سال کبیسه یعنی leap == 0 (نه 1؛ ۱ فقط تنظیم march سال بعد است).
func IsLeapYear(jy int) bool {
	result, err := jalCal(jy)
	return err == nil && result.leap == 0
}

// ToGregorian اجزای جلالی را به تاریخ میلادی YYYY-MM-DD تبدیل می‌کند.
func ToGregorian(jy, jm, jd int) (string, error) {
	if jm < 1 || jm > 12 || jd < 1 || jd > 31 {
		return "", fmt.Errorf("jalali: invalid jalali date %d/%d/%d", jy, jm, jd)
	}
	r, err := jalCal(jy)
	if err != nil {
		return "", err
	}
	maxDay := 30
	if jm <= 6 {
		maxDay = 31
	} else if jm == 12 && r.leap == 0 {
		maxDay = 30
	} else if jm == 12 {
		maxDay = 29
	}
	if jd > maxDay {
		return "", fmt.Errorf("jalali: invalid jalali date %d/%d/%d", jy, jm, jd)
	}
	jdn := g2d(r.gy, 3, r.march) + (jm-1)*31 - div(jm, 7)*(jm-7) + jd - 1
	gy, gm, gd := d2g(jdn)
	return fmt.Sprintf("%04d-%02d-%02d", gy, gm, gd), nil
}

// gregorianDaysIn تعداد روزهای ماه میلادی را برمی‌گرداند.
func gregorianDaysIn(year, month int) int {
	switch month {
	case 4, 6, 9, 11:
		return 30
	case 2:
		if (year%4 == 0 && year%100 != 0) || year%400 == 0 {
			return 29
		}
		return 28
	default:
		return 31
	}
}
