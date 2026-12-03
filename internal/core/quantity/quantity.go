// Package quantity — نوع مقدار کالا در بارآور
//
// مقدار کالا به‌صورت INTEGER با مقیاس مشخص ذخیره می‌شود.
// برای کالاهای اعشاری، مقدار در مقیاس ضرب می‌شود (مثلاً وزن با دقت ۳ رقم: مقدار × ۱۰۰۰).
package quantity

import (
	"fmt"
)

// Quantity مقدار کالا با Value و Scale
type Quantity struct {
	Value int64 // مقدار ذخیره‌شده (در مقیاس)
	Scale int32 // مقیاس (۱ = صحیح، ۱۰ = یک رقم اعشار، ۱۰۰۰ = سه رقم اعشار)
}

// NewFromInt ایجاد مقدار صحیح (مقیاس ۱)
func NewFromInt(v int64) Quantity {
	return Quantity{Value: v, Scale: 1}
}

// NewScaled ایجاد مقدار با مقیاس مشخص
func NewScaled(v int64, scale int32) Quantity {
	if scale <= 0 {
		scale = 1
	}
	return Quantity{Value: v, Scale: scale}
}

// ToBase تبدیل به مقدار پایه (صحیح) — گردکردن به پایین
func (q Quantity) ToBase() int64 {
	if q.Scale <= 1 {
		return q.Value
	}
	return q.Value / int64(q.Scale)
}

// AsFloat نمایش اعشاری (فقط برای نمایش، نه محاسبه)
func (q Quantity) AsFloat() float64 {
	if q.Scale <= 1 {
		return float64(q.Value)
	}
	return float64(q.Value) / float64(q.Scale)
}

// Add جمع دو مقدار — باید مقیاس یکسان داشته باشند
func (q Quantity) Add(other Quantity) (Quantity, error) {
	if q.Scale != other.Scale {
		return Quantity{}, fmt.Errorf("scale mismatch: %d vs %d", q.Scale, other.Scale)
	}
	return Quantity{Value: q.Value + other.Value, Scale: q.Scale}, nil
}

// Sub تفریق دو مقدار — باید مقیاس یکسان داشته باشند
func (q Quantity) Sub(other Quantity) (Quantity, error) {
	if q.Scale != other.Scale {
		return Quantity{}, fmt.Errorf("scale mismatch: %d vs %d", q.Scale, other.Scale)
	}
	return Quantity{Value: q.Value - other.Value, Scale: q.Scale}, nil
}

// IsNegative آیا منفی است
func (q Quantity) IsNegative() bool {
	return q.Value < 0
}

// IsPositive آیا مثبت است
func (q Quantity) IsPositive() bool {
	return q.Value > 0
}

// IsZero آیا صفر است
func (q Quantity) IsZero() bool {
	return q.Value == 0
}

// Compare مقایسه دو مقدار — باید مقیاس یکسان داشته باشند
func (q Quantity) Compare(other Quantity) (int, error) {
	if q.Scale != other.Scale {
		return 0, fmt.Errorf("scale mismatch: %d vs %d", q.Scale, other.Scale)
	}
	if q.Value < other.Value {
		return -1, nil
	}
	if q.Value > other.Value {
		return 1, nil
	}
	return 0, nil
}

// Negate قرینه
func (q Quantity) Negate() Quantity {
	return Quantity{Value: -q.Value, Scale: q.Scale}
}

// Abs مقدار مطلق
func (q Quantity) Abs() Quantity {
	if q.Value < 0 {
		return Quantity{Value: -q.Value, Scale: q.Scale}
	}
	return q
}

// ConvertToBase تبدیل مقدار با واحد مبدا به واحد پایه
// ضریب تبدیل به‌صورت کسر صورت/مخرج دقیق ذخیره می‌شود (ADR-006)
func (q Quantity) ConvertToBase(numerator, denominator int64) (Quantity, error) {
	if denominator == 0 {
		return Quantity{}, fmt.Errorf("denominator cannot be zero")
	}
	if numerator <= 0 || denominator <= 0 {
		return Quantity{}, fmt.Errorf("conversion factor must be positive: %d/%d", numerator, denominator)
	}
	// مقدار پایه = مقدار × (صورت / مخرج)
	// برای دقت: ابتدا ضرب، سپس تقسیم
	result := q.Value * numerator / denominator
	return Quantity{Value: result, Scale: q.Scale}, nil
}

// String نمایش متنی
func (q Quantity) String() string {
	if q.Scale <= 1 {
		return fmt.Sprintf("%d", q.Value)
	}
	return fmt.Sprintf("%.3f", q.AsFloat())
}
