#!/usr/bin/env bash
# آزمون دود پوسته دسکتاپ در محیط بدون نمایشگر (Xvfb)
#
# پیش‌نیازها: Xvfb، xdotool، imagemagick، webkit2gtk-4.1 + gtk3
#   Debian/Ubuntu: sudo apt-get install -y xvfb xdotool imagemagick \
#                    libwebkit2gtk-4.1-dev libgtk-3-dev
#
# چه چیزی بررسی می‌شود:
#   1) باینری دسکتاپ ساخته می‌شود
#   2) پنجره روی Xvfb باز می‌شود (عنوان «بارآور» پیدا می‌شود)
#   3) تصویر پنجره خالی نیست (تعداد رنگ‌ها > ۱۰)
#   4) رابط کاربری واقعاً از API داده گرفته است (لاگ درخواست‌ها)
set -euo pipefail

cd "$(dirname "$0")/.."

for tool in Xvfb xdotool import convert; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "ابزار لازم نصب نیست: $tool" >&2
    exit 1
  fi
done

echo "== ساخت بسته دسکتاپ"
./scripts/build-desktop.sh >/tmp/desktop-build.log 2>&1 || {
  echo "بیلد دسکتاپ شکست خورد:"; tail -20 /tmp/desktop-build.log; exit 1
}

DATA_DIR="$(mktemp -d)"
LOG=/tmp/baaravar-desktop.log
SHOT=/tmp/baaravar-desktop.png
export DISPLAY=:99

cleanup() {
  [ -n "${APP_PID:-}" ] && kill "$APP_PID" 2>/dev/null || true
  [ -n "${XVFB_PID:-}" ] && kill "$XVFB_PID" 2>/dev/null || true
  rm -rf "$DATA_DIR"
}
trap cleanup EXIT

echo "== راه‌اندازی Xvfb روی :99"
Xvfb :99 -screen 0 1280x800x24 >/tmp/xvfb.log 2>&1 &
XVFB_PID=$!
sleep 2

echo "== اجرای پوسته دسکتاپ"
BARAVAR_DATA_DIR="$DATA_DIR" ./desktop/build/bin/baaravar-desktop >"$LOG" 2>&1 &
APP_PID=$!

echo "== انتظار برای پنجره"
FOUND=0
for _ in $(seq 1 30); do
  if ! kill -0 "$APP_PID" 2>/dev/null; then
    echo "برنامه پیش از باز شدن پنجره خارج شد:"; tail -20 "$LOG"; exit 1
  fi
  if xdotool search --name "بارآور" >/dev/null 2>&1; then
    FOUND=1
    break
  fi
  sleep 1
done
if [ "$FOUND" -ne 1 ]; then
  echo "پنجره‌ای با عنوان «بارآور» پیدا نشد:"; tail -20 "$LOG"; exit 1
fi
echo "   پنجره پیدا شد"

sleep 3
import -window root "$SHOT"
COLORS="$(convert "$SHOT" -format %k info:)"
echo "   تعداد رنگ تصویر: $COLORS"
if [ "${COLORS:-0}" -lt 10 ]; then
  echo "تصویر پنجره خالی است (کمتر از ۱۰ رنگ)" >&2
  exit 1
fi

echo "== بررسی دریافت داده از API"
if ! grep -q "GET /api/" "$LOG"; then
  echo "رابط کاربری هیچ درخواستی به API نفرستاد:" >&2
  tail -20 "$LOG"
  exit 1
fi
API_CALLS="$(grep -c "GET /api/" "$LOG")"
echo "   درخواست‌های API: $API_CALLS"

echo "== بررسی پایگاه‌داده و دوره مالی پوسته دسکتاپ"
DB="$DATA_DIR/baravar.db"
if [ ! -f "$DB" ]; then
  echo "پایگاه‌داده ساخته نشد: $DB" >&2
  exit 1
fi
DIR_MODE="$(stat -c %a "$DATA_DIR")"
DB_MODE="$(stat -c %a "$DB")"
echo "   مجوز پوشه داده: $DIR_MODE — مجوز فایل پایگاه‌داده: $DB_MODE"
if [ "$DIR_MODE" != "700" ] || [ "$DB_MODE" != "600" ]; then
  echo "مجوزها محدود نیستند (انتظار 700/600)" >&2
  exit 1
fi
go build -o bin/baravar ./cmd/baravar
if ! ./bin/baravar health-check --db "$DB" >/tmp/desktop-health.log 2>&1; then
  echo "بررسی سلامت پایگاه‌داده دسکتاپ شکست خورد:"; cat /tmp/desktop-health.log; exit 1
fi
if ! grep -q "دوره مالی باز برای امروز" /tmp/desktop-health.log; then
  echo "دوره مالی جاری در پایگاه‌داده دسکتاپ ساخته نشده:"; cat /tmp/desktop-health.log; exit 1
fi
echo "   دوره مالی جاری موجود است"

echo "== موفق: پوسته دسکتاپ در محیط بدون نمایشگر بالا آمد، داده گرفت و پایگاه‌داده سالم است"
