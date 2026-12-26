package cash

import (
	"strings"

	"github.com/d3l4var/baaravar/internal/core/idempotency"
)

// requestKey کلید عملیات و هش محتوای درخواست را از کلید ایدمپوتنسی مشتری
// می‌سازد. کلید خالی یعنی «بدون بازپخش» (فراخوان داخلی/آزمون)؛ لایهٔ API
// هدر Idempotency-Key را برای این مسیرها الزامی می‌کند.
func requestKey(scope, clientKey string, payload any) (string, string, error) {
	if strings.TrimSpace(clientKey) == "" {
		return "", "", nil
	}
	hash, err := idempotency.Hash(payload)
	if err != nil {
		return "", "", err
	}
	return idempotency.Key(scope, clientKey), hash, nil
}

// hashAllocation شکل پایدار تخصیص برای هش محتوا (فیلدهای صادرشده با برچسب json).
type hashAllocation struct {
	ReceivableID string `json:"receivableId"`
	PayableID    string `json:"payableId"`
	Amount       int64  `json:"amount"`
}

func hashAllocations(in []Allocation) []hashAllocation {
	out := make([]hashAllocation, 0, len(in))
	for _, a := range in {
		out = append(out, hashAllocation{ReceivableID: a.ReceivableID, PayableID: a.PayableID, Amount: a.Amount})
	}
	return out
}

// cashPostHash محتوای پایدار درخواست دریافت/پرداخت.
type cashPostHash struct {
	CashAccountID  string           `json:"cashAccountId"`
	ContactID      string           `json:"contactId"`
	Amount         int64            `json:"amount"`
	FinancialDate  string           `json:"financialDate"`
	Description    string           `json:"description"`
	AllocationMode string           `json:"allocationMode"`
	Allocations    []hashAllocation `json:"allocations"`
}

// cashMoveHash محتوای پایدار درخواست انتقال/تسویه کارت‌خوان.
type cashMoveHash struct {
	FromID        string `json:"fromId"`
	ToID          string `json:"toId"`
	MoveAmount    int64  `json:"moveAmount"`
	CreditAmount  int64  `json:"creditAmount"`
	Fee           int64  `json:"fee"`
	EventType     string `json:"eventType"`
	FinancialDate string `json:"financialDate"`
	Description   string `json:"description"`
}

// cashAdjustHash محتوای پایدار درخواست تعدیل مانده.
type cashAdjustHash struct {
	AccountID     string `json:"accountId"`
	ActualBalance int64  `json:"actualBalance"`
	Reason        string `json:"reason"`
	FinancialDate string `json:"financialDate"`
}
