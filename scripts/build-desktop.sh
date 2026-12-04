#!/usr/bin/env bash
# ساخت نسخه دسکتاپ بارآور
#
# پوسته دسکتاپ همان سرور و همان رابط کاربری را داخل یک پنجره بومی اجرا می‌کند
# (Wails v2 + WebKitGTK). فایل‌های رابط کاربری داخل باینری جاسازی می‌شوند،
# بنابراین بیلد با `go build` انجام می‌شود و به CLI خارجی نیاز نیست.
#
# پیش‌نیازها (Linux): webkit2gtk-4.1، gtk3
#   sudo pacman -S webkit2gtk-4.1 gtk3
#
# خروجی: desktop/build/bin/baaravar-desktop
set -euo pipefail

cd "$(dirname "$0")/.."

echo "== ساخت رابط کاربری"
if [ ! -d frontend/node_modules ]; then
  (cd frontend && npm install --registry=https://registry.npmmirror.com)
fi
(cd frontend && npm run build)

echo "== کپی فایل‌های رابط کاربری برای جاسازی"
rm -rf desktop/web
cp -r frontend/dist desktop/web

echo "== بیلد پوسته دسکتاپ"
mkdir -p desktop/build/bin
(cd desktop && go build -tags "desktop,production,webkit2_41" -trimpath -ldflags "-s -w" -o build/bin/baaravar-desktop .)

echo "== آماده: desktop/build/bin/baaravar-desktop"
ls -lh desktop/build/bin/
