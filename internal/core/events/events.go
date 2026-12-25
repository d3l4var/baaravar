// Package events — هسته رویدادهای کسب‌وکار بارآور
//
// هر عملیات تجاری یک هویت مرکزی دارد (business_event).
// هر رویداد فقط یک بار اجازه ایجاد اثر حسابداری دارد (Idempotency - ADR-007).
package events

import (
	"time"
)

// EventType نوع رویداد کسب‌وکار
//
// کاتالوگ کامل در MODULE_CONTRACTS.md بخش ۵ آمده است.
type EventType string

const (
	// رویدادهای فروش
	EventTypeSalePosted   EventType = "sale.posted"
	EventTypeSaleReversed EventType = "sale.reversed"

	// رویدادهای خرید
	EventTypePurchasePosted   EventType = "purchase.posted"
	EventTypePurchaseReceived EventType = "purchase.received"
	EventTypePurchaseReturned EventType = "purchase.returned"

	// رویدادهای انبار
	EventTypeStockAdjusted    EventType = "stock.adjusted"
	EventTypeStockTransferred EventType = "stock.transferred"

	// رویدادهای صندوق
	EventTypeCashReceived EventType = "cash.received"
	EventTypeCashPaid     EventType = "cash.paid"
	// انتقال بین حساب‌ها و تسویه کارت‌خوان (بدون دریافت/پرداخت بیرونی)
	EventTypeCashTransfer  EventType = "cash.transfer"
	EventTypePOSSettlement EventType = "pos.settlement"
	// چک و سفته
	EventTypeChequeReceived                   EventType = "cheque.received"
	EventTypeChequePaid                       EventType = "cheque.paid"
	EventTypeChequeCollected                  EventType = "cheque.collected"
	EventTypeChequeBounced                    EventType = "cheque.bounced"
	EventTypeChequeSettled                    EventType = "cheque.settled"
	EventTypeCustomerChequePrepayment         EventType = "customer.cheque.prepayment"
	EventTypeSupplierChequePrepayment         EventType = "supplier.cheque.prepayment"
	EventTypeCustomerChequePrepaymentReversal EventType = "customer.cheque.prepayment.reversal"
	// تعدیل دستی مانده صندوق/بانک
	EventTypeCashAdjustIncrease EventType = "cash.adjustment_increase"
	EventTypeCashAdjustDecrease EventType = "cash.adjustment_decrease"

	// رویدادهای هزینه
	EventTypeExpenseRecorded EventType = "expense.recorded"

	// رویدادهای ارزش‌گذاری
	EventTypeInventoryRevalued EventType = "inventory.revalued"
	EventTypeCostMethodChanged EventType = "cost.method_changed"

	// رویدادهای دوره مالی
	EventTypeFiscalPeriodClosed EventType = "fiscal_period.closed"
	// سند اصلاحی دستی (P0-0057 / Migration 0060)
	EventTypeJournalAdjustment EventType = "journal.adjustment"
)

// EventStatus وضعیت پردازش رویداد
//
// نکته حیاتی: وضعیت processing نباید در دیتابیس ذخیره شود.
// ایجاد رویداد، اعمال اثرات و قطعی‌سازی در یک تراکنش انجام می‌شوند.
// اگر شکست بخورد، تراکنش Rollback می‌شود (REV-010).
type EventStatus string

const (
	EventStatusPosted   EventStatus = "posted"
	EventStatusReversed EventStatus = "reversed"
)

// BusinessEvent هویت مرکزی یک عملیات تجاری
type BusinessEvent struct {
	ID               string      // UUID یکتا
	EventType        EventType   // نوع رویداد
	SourceDocumentID string      // شناسه سند منبع
	SourceDocType    string      // نوع سند منبع (sale, purchase, stock_doc, ...)
	OccurredAt       time.Time   // زمان وقوع (UTC)
	FinancialDate    string      // تاریخ مالی (ISO-8601 میلادی)
	FiscalPeriodID   string      // دوره مالی مرتبط
	IdempotencyKey   string      // کلید یکتایی برای جلوگیری از اثر تکراری
	ContentHash      string      // Hash محتوای درخواست (REV-010)
	Status           EventStatus // وضعیت پردازش
}

// IdempotencyRecord رکورد یکتایی عملیات
type IdempotencyRecord struct {
	Key         string    // کلید یکتایی (معمولاً ترکیب نوع + شناسه سند)
	ContentHash string    // Hash محتوای درخواست
	EventID     string    // شناسه رویداد ایجادشده (در صورت موفقیت)
	Result      string    // نتیجه سریالی‌شده (در صورت موفقیت)
	ProcessedAt time.Time // زمان پردازش
}

// MatchResult نتیجه بررسی Idempotency
type MatchResult int

const (
	MatchNotFound MatchResult = iota // کلید قبلاً استفاده نشده
	MatchExact                       // کلید قبلاً استفاده شده با محتوای یکسان
	MatchConflict                    // کلید قبلاً استفاده شده با محتوای متفاوت
)

// IsValid بررسی اعتبار نوع رویداد
func (et EventType) IsValid() bool {
	switch et {
	case EventTypeSalePosted, EventTypeSaleReversed,
		EventTypePurchasePosted, EventTypePurchaseReceived, EventTypePurchaseReturned,
		EventTypeStockAdjusted, EventTypeStockTransferred,
		EventTypeCashReceived, EventTypeCashPaid,
		EventTypeCashTransfer, EventTypePOSSettlement,
		EventTypeChequeReceived, EventTypeChequePaid, EventTypeChequeCollected,
		EventTypeChequeBounced, EventTypeChequeSettled,
		EventTypeCustomerChequePrepayment, EventTypeSupplierChequePrepayment,
		EventTypeCustomerChequePrepaymentReversal,
		EventTypeCashAdjustIncrease, EventTypeCashAdjustDecrease,
		EventTypeExpenseRecorded,
		EventTypeInventoryRevalued, EventTypeCostMethodChanged,
		EventTypeFiscalPeriodClosed, EventTypeJournalAdjustment:
		return true
	}
	return false
}

// AllowedEffects اثرات مجاز برای هر نوع رویداد
// هر رویداد فقط اثرات مجاز خود را می‌تواند ایجاد کند.
func (et EventType) AllowedEffects() []string {
	switch et {
	case EventTypeSalePosted:
		return []string{"sale_document", "stock_issue", "cost_allocation", "journal_entry", "receivable_or_cash"}
	case EventTypeSaleReversed:
		return []string{"reverse_sale", "stock_return", "reverse_cost", "reverse_journal"}
	case EventTypePurchasePosted:
		return []string{"purchase_document", "stock_receipt", "cost_layer", "journal_entry", "payable_or_cash"}
	case EventTypePurchaseReceived:
		return []string{"stock_receipt"}
	case EventTypePurchaseReturned:
		return []string{"purchase_return", "stock_issue", "reverse_cost_layer"}
	case EventTypeStockAdjusted:
		return []string{"stock_movement", "journal_entry"}
	case EventTypeStockTransferred:
		return []string{"stock_movement", "cost_transfer"}
	case EventTypeCashReceived:
		return []string{"cash_transaction", "receivable_allocation", "journal_entry"}
	case EventTypeCashTransfer, EventTypePOSSettlement:
		return []string{"cash_transaction", "journal_entry"}
	case EventTypeChequeReceived, EventTypeChequePaid, EventTypeChequeCollected,
		EventTypeChequeBounced, EventTypeChequeSettled:
		return []string{"cheque", "journal_entry"}
	case EventTypeCustomerChequePrepayment, EventTypeSupplierChequePrepayment,
		EventTypeCustomerChequePrepaymentReversal:
		return []string{"prepayment_reclassification", "journal_entry"}
	case EventTypeCashAdjustIncrease, EventTypeCashAdjustDecrease:
		return []string{"cash_transaction", "journal_entry"}
	case EventTypeCashPaid:
		return []string{"cash_transaction", "payable_allocation", "journal_entry"}
	case EventTypeExpenseRecorded:
		return []string{"expense_document", "cash_transaction", "journal_entry"}
	case EventTypeInventoryRevalued:
		return []string{"cost_revaluation", "journal_entry"}
	case EventTypeCostMethodChanged:
		return []string{"cost_transfer", "journal_entry"}
	case EventTypeFiscalPeriodClosed:
		return []string{"closing_journal", "balance_transfer"}
	case EventTypeJournalAdjustment:
		return []string{"journal_entry"}
	default:
		return nil
	}
}
