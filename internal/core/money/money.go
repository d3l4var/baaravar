// Package money — نوع پولی بارآور
//
// مبلغ به‌صورت INTEGER بر حسب ریال ذخیره می‌شود.
// استفاده از float برای مبلغ ممنوع است (ADR-006).
package money

import (
	"fmt"
	"math"
	"math/big"
)

// Money مبلغ ریالی به‌صورت عدد صحیح ۶۴ بیتی
type Money int64

// صفر
var Zero Money = 0

// New ایجاد مبلغ از مقدار ریال
func New(rial int64) Money {
	return Money(rial)
}

// FromToman تبدیل تومان به ریال (ضرب در ۱۰)
func FromToman(toman int64) Money {
	return Money(toman * 10)
}

// ToToman تبدیل ریال به تومان (تقسیم بر ۱۰)
func (m Money) ToToman() int64 {
	return int64(m) / 10
}

// Rial مقدار ریال
func (m Money) Rial() int64 {
	return int64(m)
}

// Add جمع دو مبلغ با بررسی سرریز
func (m Money) Add(other Money) (Money, error) {
	// بررسی سرریز
	if other > 0 && m > math.MaxInt64-other {
		return 0, fmt.Errorf("money overflow: %d + %d", m, other)
	}
	if other < 0 && m < math.MinInt64-other {
		return 0, fmt.Errorf("money underflow: %d + %d", m, other)
	}
	return m + other, nil
}

// Sub تفریق دو مبلغ با بررسی سرریز
func (m Money) Sub(other Money) (Money, error) {
	if other == Money(math.MinInt64) {
		if m >= 0 {
			return 0, fmt.Errorf("money overflow: %d - %d", m, other)
		}
		// m - MinInt64 is representable only when m is negative.
		return Money(int64(m) - int64(other)), nil
	}
	return m.Add(-other)
}

// Mul ضرب مبلغ در ضریب صحیح با بررسی سرریز
func (m Money) Mul(factor int64) (Money, error) {
	v, err := MulInt64(int64(m), factor)
	return Money(v), err
}

// IsNegative آیا منفی است
func (m Money) IsNegative() bool {
	return m < 0
}

// IsPositive آیا مثبت است
func (m Money) IsPositive() bool {
	return m > 0
}

// IsZero آیا صفر است
func (m Money) IsZero() bool {
	return m == 0
}

// Abs مقدار مطلق
func (m Money) Abs() Money {
	// MinInt64 has no positive int64 representation. Use AbsChecked when
	// the result participates in financial arithmetic.
	if m == Money(math.MinInt64) {
		return m
	}
	if m < 0 {
		return -m
	}
	return m
}

// AbsChecked returns the absolute value or an overflow error for MinInt64.
func (m Money) AbsChecked() (Money, error) {
	if m == Money(math.MinInt64) {
		return 0, fmt.Errorf("money overflow: abs(%d)", m)
	}
	if m < 0 {
		return -m, nil
	}
	return m, nil
}

// Compare مقایسه دو مبلغ: -1, 0, 1
func (m Money) Compare(other Money) int {
	if m < other {
		return -1
	}
	if m > other {
		return 1
	}
	return 0
}

// String نمایش متنی به ریال
func (m Money) String() string {
	return fmt.Sprintf("%d ریال", int64(m))
}

// StringToman نمایش متنی به تومان
func (m Money) StringToman() string {
	return fmt.Sprintf("%d تومان", m.ToToman())
}

// Sum جمع چند مبلغ با بررسی سرریز
func Sum(amounts ...Money) (Money, error) {
	var total Money
	for _, a := range amounts {
		var err error
		total, err = total.Add(a)
		if err != nil {
			return 0, fmt.Errorf("sum failed: %w", err)
		}
	}
	return total, nil
}

// MulInt64 ضرب دو عدد صحیح با کنترل سرریز (برای مبالغ سطر فاکتور).
func MulInt64(a, b int64) (int64, error) {
	if a == 0 || b == 0 {
		return 0, nil
	}
	v := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	if !v.IsInt64() {
		return 0, fmt.Errorf("money overflow: %d * %d", a, b)
	}
	return v.Int64(), nil
}

// FromTomanChecked converts toman to rial without silently overflowing.
func FromTomanChecked(toman int64) (Money, error) {
	rial, err := MulInt64(toman, 10)
	if err != nil {
		return 0, err
	}
	return Money(rial), nil
}

// AddInt64 جمع دو عدد صحیح با کنترل سرریز.
func AddInt64(a, b int64) (int64, error) {
	v := a + b
	if (b > 0 && v < a) || (b < 0 && v > a) {
		return 0, fmt.Errorf("money overflow: %d + %d", a, b)
	}
	return v, nil
}

// MulDiv محاسبه دقیق a×b÷c با big.Int — بدون سرریز میانی و بدون خطای گردکردن.
// در محاسبات بهای تمام‌شده (ارزش × مقدار ÷ موجودی) استفاده می‌شود.
// اگر نتیجه در بازه int64 نگنجد خطا برمی‌گرداند (به‌جای قطع خاموش).
func MulDiv(a, b, c int64) (int64, error) {
	if c == 0 {
		return 0, fmt.Errorf("money: division by zero in MulDiv(%d, %d, 0)", a, b)
	}
	r := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	r.Quo(r, big.NewInt(c))
	if !r.IsInt64() {
		return 0, fmt.Errorf("money overflow: %d * %d / %d does not fit in int64", a, b, c)
	}
	return r.Int64(), nil
}
