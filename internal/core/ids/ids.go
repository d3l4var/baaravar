// Package ids — تولید شناسه یکتای متنی (UUID v4 در قالب TEXT)
//
// طبق استاندارد ذخیره‌سازی بارآور، شناسه‌ها TEXT هستند (ADR-006 / ARCHITECTURE §8.3).
package ids

import (
	"crypto/rand"
	"encoding/hex"
)

// New شناسه یکتا با پیشوند مشخص تولید می‌کند (مثلاً "je-1f3c...").
// پیشوند برای خوانایی و ردیابی در دیتابیس استفاده می‌شود.
func New(prefix string) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand در عمل شکست نمی‌خورد؛ در صورت شکست panic امن‌تر از
		// تولید شناسه تکراری و ثبت مالی نادرست است.
		panic("ids: cannot read random bytes: " + err.Error())
	}
	// UUID v4
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	s := hex.EncodeToString(b[:])
	dashed := s[0:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:32]
	if prefix == "" {
		return dashed
	}
	return prefix + "-" + dashed
}
