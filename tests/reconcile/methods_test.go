package reconcile_test

import "github.com/d3l4var/baaravar/internal/costing"

// reconcileMethods روش‌های بهای تمام‌شده‌ای است که هر سناریوی دروازهٔ تطبیق باید
// تحت هر دو اجرا شود (FINANCIAL_RECONCILIATION_GATE — ماتریس دو روش R01..R25).
var reconcileMethods = []string{costing.MethodMovingAverage, costing.MethodFIFO}
