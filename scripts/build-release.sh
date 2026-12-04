#!/usr/bin/env bash
# ساخت بسته انتشار بارآور
#
# استفاده:
#   VERSION=0.1.0 scripts/build-release.sh
#
# خروجی: dist/baaravar-<version>-<os>-<arch>.tar.gz همراه checksum
# محتوا: باینری baravar، پوشه migrations، رابط کاربری ساخته‌شده (web/)، README
set -euo pipefail

cd "$(dirname "$0")/.."

VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo none)"
OS="$(go env GOOS)"
ARCH="$(go env GOARCH)"
NAME="baaravar-${VERSION}-${OS}-${ARCH}"
OUT="dist/${NAME}"

echo "== ساخت بسته ${NAME}"
rm -rf "${OUT}"
mkdir -p "${OUT}"

echo "== بیلد باینری (version=${VERSION}+${COMMIT})"
go build -trimpath -ldflags "-s -w -X main.version=${VERSION}+${COMMIT}" \
  -o "${OUT}/baravar" ./cmd/baravar

echo "== کپی Migrationها"
cp -r migrations "${OUT}/migrations"

if [ -d frontend/dist ]; then
  echo "== کپی رابط کاربری"
  cp -r frontend/dist "${OUT}/web"
else
  echo "!! frontend/dist وجود ندارد؛ رابط کاربری در بسته نیست (cd frontend && npm run build)"
fi

for f in README.md LICENSE docs; do
  [ -e "$f" ] && cp -r "$f" "${OUT}/"
done

cat > "${OUT}/RUN.txt" <<EOF
بارآور ${VERSION}+${COMMIT} (${OS}/${ARCH})

اجرا:
  1) ./baravar migrate up          # ساخت/به‌روزرسانی پایگاه‌داده
  2) ./baravar serve --web web     # سرور محلی روی http://127.0.0.1:8080
  3) ./baravar backup              # پشتیبان‌گیری دستی
  4) ./baravar health-check        # بررسی سلامت داده‌ها
EOF

echo "== ساخت آرشیو"
tar -czf "dist/${NAME}.tar.gz" -C dist "${NAME}"
if command -v sha256sum >/dev/null 2>&1; then
  (cd dist && sha256sum "${NAME}.tar.gz" > "${NAME}.tar.gz.sha256")
fi

echo "== آماده: dist/${NAME}.tar.gz"
ls -lh "dist/${NAME}.tar.gz"
