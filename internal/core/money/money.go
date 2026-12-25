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
	return m.Add(-other)
}

// Mul ضرب مبلغ در ضریب صحیح با بررسی سرریز
func (m Money) Mul(factor int64) (Money, error) {
	if m == 0 || factor == 0 {
		return Zero, nil
	}
	// بررسی سرریز (مقایسه در دامنه int64 انجام می‌شود)
	v := int64(m)
	if v > 0 && factor > 0 && v > math.MaxInt64/factor {
		return 0, fmt.Errorf("money overflow: %d * %d", m, factor)
	}
	if v < 0 && factor < 0 && v < math.MaxInt64/factor {
		return 0, fmt.Errorf("money overflow: %d * %d", m, factor)
	}
	if v > 0 && factor < 0 && v > math.MinInt64/factor {
		return 0, fmt.Errorf("money underflow: %d * %d", m, factor)
	}
	if v < 0 && factor > 0 && v < math.MinInt64/factor {
		return 0, fmt.Errorf("money underflow: %d * %d", m, factor)
	}
	return m * Money(factor), nil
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
	if m < 0 {
		return -m
	}
	return m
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
	v := a * b
	if v/b != a {
		return 0, fmt.Errorf("money overflow: %d * %d", a, b)
	}
	return v, nil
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


// ProportionalDelta allocates the incremental share of total for a quantity
// interval. Using cumulative boundaries makes the sum of all partial
// allocations equal total, including any integer-division remainder.
func ProportionalDelta(total, alreadyAllocated, allocating, denominator int64) (int64, error) {
	if total < 0 || denominator <= 0 || alreadyAllocated < 0 || allocating < 0 {
		return 0, fmt.Errorf("money: invalid proportional allocation")
	}
	newAllocated, err := AddInt64(alreadyAllocated, allocating)
	if err != nil {
		return 0, err
	}
	if newAllocated > denominator {
		return 0, fmt.Errorf("money: proportional allocation exceeds denominator")
	}
	upTo, err := MulDiv(total, newAllocated, denominator)
	if err != nil {
		return 0, err
	}
	before, err := MulDiv(total, alreadyAllocated, denominator)
	if err != nil {
		return 0, err
	}
	return upTo - before, nil
}
