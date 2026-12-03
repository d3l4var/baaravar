// Package main — نقطه ورود بارآور
//
// بارآور نرم‌افزار حسابداری و مدیریت فروشگاه تک‌کاربره است.
// معماری: Modular Monolith + Local-First (ADR-001)
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		return
	}

	cmd := os.Args[1]
	switch cmd {
	case "migrate":
		fmt.Println("[baravar] Migration command — هنوز پیاده‌سازی نشده")
		fmt.Println("[baravar] برای اجرای Migration از اسکریپت‌های SQL در پوشه migrations/ استفاده کنید")
	case "serve":
		fmt.Println("[baravar] سرور API — هنوز پیاده‌سازی نشده")
	case "version":
		fmt.Println("baravar v0.0.1-dev")
	case "health-check":
		fmt.Println("[baravar] بررسی سلامت — هنوز پیاده‌سازی نشده")
	case "backup":
		fmt.Println("[baravar] پشتیبان‌گیری — هنوز پیاده‌سازی نشده")
	case "restore":
		fmt.Println("[baravar] بازیابی — هنوز پیاده‌سازی نشده")
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "دستور ناشناخته: %s\n", cmd)
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`بارآور — نرم‌افزار حسابداری و مدیریت فروشگاه

استفاده:
  baravar <command> [flags]

دستورات:
  migrate       اجرای Migration پایگاه داده
  serve         اجرای سرور API
  backup        پشتیبان‌گیری از دیتابیس
  restore       بازیابی از پشتیبان
  health-check  بررسی سلامت سیستم
  version       نمایش نسخه
  help          نمایش این راهنما

مثال:
  baravar migrate up
  baravar migrate status
  baravar serve --port 8080`)
}
