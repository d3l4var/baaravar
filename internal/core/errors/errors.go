// Package errors — خطاهای دامنه‌ای بارآور
//
// خطاهای دامنه‌ای از خطاهای زیرساختی تفکیک می‌شوند.
// هر خطای دامنه‌ای پیام فارسی قابل نمایش به کاربر دارد.
package errors

import (
	"errors"
	"fmt"
)

// Code کد خطای دامنه‌ای
type Code string

const (
	// خطاهای حسابداری
	CodeUnbalancedJournal      Code = "unbalanced_journal"
	CodePostedDocImmutable     Code = "posted_doc_immutable"
	CodeDuplicateEffect        Code = "duplicate_effect"
	CodePeriodClosed           Code = "period_closed"
	CodeAccountNotFound        Code = "account_not_found"
	CodeControlAccountMismatch Code = "control_account_mismatch"

	// خطاهای انبارداری
	CodeInsufficientStock    Code = "insufficient_stock"
	CodeStockNotFound        Code = "stock_not_found"
	CodeNegativeStockBlocked Code = "negative_stock_blocked"
	CodeValuationPending     Code = "valuation_pending"
	CodeConversionInvalid    Code = "conversion_invalid"

	// خطاهای فروش/خرید
	CodeDocumentNotFound  Code = "document_not_found"
	CodeReturnExceedsOrig Code = "return_exceeds_original"
	CodeBarcodeDuplicate  Code = "barcode_duplicate"
	CodeProductNotFound   Code = "product_not_found"
	CodeSupplierNotFound  Code = "supplier_not_found"
	CodeCustomerNotFound  Code = "customer_not_found"

	// خطاهای صندوق/بانک
	CodeCashAccountNotFound Code = "cash_account_not_found"
	CodeAllocationExceeds   Code = "allocation_exceeds"

	// خطاهای عمومی
	CodeValidationFailed Code = "validation_failed"
	CodeConflict         Code = "conflict"
	CodeNotFound         Code = "not_found"
	CodeUnauthorized     Code = "unauthorized"
)

// DomainError خطای دامنه‌ای با کد و پیام فارسی
type DomainError struct {
	Code    Code
	Message string // پیام فارسی برای کاربر
	Detail  string // جزئیات فنی (اختیاری)
	Err     error  // خطای اصلی (اختیاری)
}

func (e *DomainError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("[%s] %s: %s", e.Code, e.Message, e.Detail)
	}
	return fmt.Sprintf("[%s] %s", e.Code, e.Message)
}

func (e *DomainError) Unwrap() error {
	return e.Err
}

// New ایجاد خطای دامنه‌ای جدید
func New(code Code, message string) *DomainError {
	return &DomainError{Code: code, Message: message}
}

// NewWithDetail ایجاد خطای دامنه‌ای با جزئیات
func NewWithDetail(code Code, message, detail string) *DomainError {
	return &DomainError{Code: code, Message: message, Detail: detail}
}

// Wrap بسته‌بندی خطای زیرساختی در خطای دامنه‌ای
func Wrap(code Code, message string, err error) *DomainError {
	return &DomainError{Code: code, Message: message, Err: err}
}

// Is بررسی می‌کند خطا (یا هر خطای بسته‌بندی‌شده با %w) کد مشخصی دارد.
func Is(err error, code Code) bool {
	var de *DomainError
	if errors.As(err, &de) {
		return de.Code == code
	}
	return false
}

// خطاهای آماده حسابداری

func ErrUnbalancedJournal(debit, credit int64) *DomainError {
	return NewWithDetail(CodeUnbalancedJournal,
		"سند حسابداری متوازن نیست",
		fmt.Sprintf("بدهکار: %d، بستانکار: %d", debit, credit))
}

func ErrPostedDocImmutable(docID string) *DomainError {
	return NewWithDetail(CodePostedDocImmutable,
		"سند قطعی قابل ویرایش مستقیم نیست",
		"شناسه سند: "+docID)
}

func ErrDuplicateEffect(eventID string) *DomainError {
	return NewWithDetail(CodeDuplicateEffect,
		"اثر مالی تکراری برای این رویداد ثبت شده است",
		"شناسه رویداد: "+eventID)
}

func ErrPeriodClosed(periodID string) *DomainError {
	return NewWithDetail(CodePeriodClosed,
		"دوره مالی بسته است و ثبت سند جدید مجاز نیست",
		"شناسه دوره: "+periodID)
}

// خطاهای آماده انبارداری

func ErrInsufficientStock(productID string, available, requested int64) *DomainError {
	return NewWithDetail(CodeInsufficientStock,
		"موجودی کالا کافی نیست",
		fmt.Sprintf("کالا: %s، موجود: %d، درخواست: %d", productID, available, requested))
}

func ErrReturnExceedsOriginal(itemID string, original, returning int64) *DomainError {
	return NewWithDetail(CodeReturnExceedsOrig,
		"مقدار برگشت از مقدار سند اصلی بیشتر است",
		fmt.Sprintf("قلم: %s، اصلی: %d، برگشت: %d", itemID, original, returning))
}

func ErrBarcodeDuplicate(barcode string) *DomainError {
	return NewWithDetail(CodeBarcodeDuplicate,
		"بارکد تکراری است",
		"بارکد: "+barcode)
}

func ErrAllocationExceeds(txID string, allocated, amount int64) *DomainError {
	return NewWithDetail(CodeAllocationExceeds,
		"مجموع تخصیص از مبلغ دریافت/پرداخت بیشتر است",
		fmt.Sprintf("تراکنش: %s، تخصیص: %d، مبلغ: %d", txID, allocated, amount))
}
