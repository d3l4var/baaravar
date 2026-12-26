#!/usr/bin/env bash
# ساخت بسته‌های نصب بارآور
#
# استفاده:
#   VERSION=0.2.0 scripts/package.sh                 # linux/<arch فعلی>
#   TARGET_OS=windows TARGET_ARCH=amd64 scripts/package.sh
#
# خروجی در dist/:
#   baaravar-<ver>-<os>-<arch>.tar.gz  (لینوکس)
#   baaravar-<ver>-<os>-<arch>.zip     (ویندوز)
#   baaravar_<ver>_amd64.deb           (اگر dpkg-deb موجود باشد)
#   *.sha256                            (checksum همه فایل‌ها)
set -euo pipefail

cd "$(dirname "$0")/.."

VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo none)"
TARGET_OS="${TARGET_OS:-$(go env GOOS)}"
TARGET_ARCH="${TARGET_ARCH:-$(go env GOARCH)}"
NAME="baaravar-${VERSION}-${TARGET_OS}-${TARGET_ARCH}"
STAGE="dist/${NAME}"
BIN="baravar"
[ "${TARGET_OS}" = "windows" ] && BIN="baravar.exe"

echo "== بسته ${NAME}"
rm -rf "${STAGE}"
mkdir -p "${STAGE}"

echo "== بیلد باینری"
CGO_ENABLED=0 GOOS="${TARGET_OS}" GOARCH="${TARGET_ARCH}" \
  go build -trimpath -ldflags "-s -w -X main.version=${VERSION}+${COMMIT}" \
  -o "${STAGE}/${BIN}" ./cmd/baravar

cp -r migrations "${STAGE}/migrations"

if [ -d frontend/dist ]; then
  cp -r frontend/dist "${STAGE}/web"
else
  echo "!! frontend/dist نیست؛ ابتدا: (cd frontend && npm run build)" >&2
  exit 1
fi

for f in README.md LICENSE; do
  [ -e "$f" ] && cp "$f" "${STAGE}/"
done
[ -d docs ] && cp -r docs "${STAGE}/docs"

cat > "${STAGE}/RUN.txt" <<EOF
بارآور ${VERSION}+${COMMIT} (${TARGET_OS}/${TARGET_ARCH})

اجرا:
  1) ./${BIN} migrate up          # ساخت/به‌روزرسانی پایگاه‌داده
  2) ./${BIN} serve --web web     # سرور محلی روی http://127.0.0.1:8080
  3) ./${BIN} backup              # پشتیبان‌گیری دستی
  4) ./${BIN} health-check        # بررسی سلامت داده‌ها

پایگاه‌داده در data/baravar.db ساخته می‌شود؛ برای مسیر دیگر از --db استفاده کنید.
EOF

echo "== آرشیو"
if [ "${TARGET_OS}" = "windows" ]; then
  (cd dist && zip -qr "${NAME}.zip" "${NAME}")
  ARCHIVE="dist/${NAME}.zip"
else
  tar -czf "dist/${NAME}.tar.gz" -C dist "${NAME}"
  ARCHIVE="dist/${NAME}.tar.gz"
fi

# --- بسته deb (فقط لینوکس amd64 و وقتی dpkg-deb موجود است) ---
if [ "${TARGET_OS}" = "linux" ] && [ "${TARGET_ARCH}" = "amd64" ] && command -v dpkg-deb >/dev/null 2>&1; then
  DEB_ROOT="dist/deb-root"
  rm -rf "${DEB_ROOT}"
  mkdir -p "${DEB_ROOT}/DEBIAN" "${DEB_ROOT}/usr/bin" \
           "${DEB_ROOT}/usr/share/baaravar" "${DEB_ROOT}/lib/systemd/system"

  cp "${STAGE}/${BIN}" "${DEB_ROOT}/usr/bin/baaravar"
  cp -r "${STAGE}/web" "${DEB_ROOT}/usr/share/baaravar/web"
  cp -r "${STAGE}/migrations" "${DEB_ROOT}/usr/share/baaravar/migrations"
  cp LICENSE "${DEB_ROOT}/usr/share/baaravar/" 2>/dev/null || true

  cat > "${DEB_ROOT}/DEBIAN/control" <<EOF
Package: baaravar
Version: ${VERSION}
Section: misc
Priority: optional
Architecture: amd64
Maintainer: d3l4var <d3l4var@users.noreply.github.com>
Description: نرم‌افزار حسابداری و مدیریت فروشگاه بارآور
 حسابداری دوطرفه، انبار، بهای تمام‌شده، فروش و خرید، صندوق و بانک،
 گزارش‌ها و پشتیبان‌گیری — کاملاً محلی و آفلاین.
EOF

  cat > "${DEB_ROOT}/DEBIAN/postinst" <<'EOF'
#!/bin/sh
set -e
if ! getent group baaravar >/dev/null 2>&1; then
  addgroup --system baaravar
fi
if ! getent passwd baaravar >/dev/null 2>&1; then
  adduser --system --ingroup baaravar --home /var/lib/baaravar \
    --no-create-home --shell /usr/sbin/nologin baaravar
fi
install -d -o baaravar -g baaravar -m 0700 /var/lib/baaravar /var/lib/baaravar/backups
if command -v systemctl >/dev/null 2>&1; then
  systemctl daemon-reload || true
  deb-systemd-invoke enable baaravar.service || true
  deb-systemd-invoke start baaravar.service || true
fi
echo "بارآور نصب شد؛ داده‌ها در /var/lib/baaravar نگهداری می‌شوند."
EOF
  chmod 755 "${DEB_ROOT}/DEBIAN/postinst"

  cat > "${DEB_ROOT}/lib/systemd/system/baaravar.service" <<'EOF'
[Unit]
Description=Baravar accounting server
After=local-fs.target
Wants=network.target
StartLimitIntervalSec=60
StartLimitBurst=3

[Service]
Type=simple
User=baaravar
Group=baaravar
WorkingDirectory=/usr/share/baaravar
Environment=BARAVAR_DATA_DIR=/var/lib/baaravar
UMask=0077
StateDirectory=baaravar
StateDirectoryMode=0700
ExecStart=/usr/bin/baaravar serve --db /var/lib/baaravar/baravar.db --web /usr/share/baaravar/web --host 127.0.0.1 --port 8080
Restart=on-failure
RestartSec=5
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/baaravar

[Install]
WantedBy=multi-user.target
EOF

  dpkg-deb --build --root-owner-group "${DEB_ROOT}" "dist/baaravar_${VERSION}_amd64.deb" >/dev/null
  rm -rf "${DEB_ROOT}"
  echo "== deb آماده: dist/baaravar_${VERSION}_amd64.deb"
fi

echo "== checksum"
if command -v sha256sum >/dev/null 2>&1; then
  (cd dist && sha256sum "$(basename "${ARCHIVE}")" > "$(basename "${ARCHIVE}").sha256")
fi

echo "== آماده: ${ARCHIVE}"
ls -lh "${ARCHIVE}"
