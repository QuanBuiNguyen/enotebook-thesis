#!/bin/sh
# Fetch frontend vendor dependencies from node_modules -> public/vendor/
# Runs inside Docker build (alpine with node_modules installed)

set -e

PUBLIC=${1:-backend/public}
NM="$PUBLIC/node_modules"
VENDOR="$PUBLIC/vendor"

mkdir -p "$VENDOR/js" "$VENDOR/css" "$VENDOR/webfonts" "$VENDOR/fonts"

# HTMX
cp "$NM/htmx.org/dist/htmx.min.js" "$VENDOR/js/"
cp "$NM/htmx.org/dist/ext/ws.js" "$VENDOR/js/htmx-ws.js"

# Alpine.js
cp "$NM/alpinejs/dist/cdn.min.js" "$VENDOR/js/alpine.min.js"

# Chart.js
cp "$NM/chart.js/dist/chart.umd.min.js" "$VENDOR/js/"

# Font Awesome
cp "$NM/@fortawesome/fontawesome-free/css/all.min.css" "$VENDOR/css/"
cp "$NM/@fortawesome/fontawesome-free/webfonts/"*.woff2 "$VENDOR/webfonts/"
cp "$NM/@fortawesome/fontawesome-free/webfonts/"*.ttf "$VENDOR/webfonts/"

# Fontsource Inter — CSS at vendor/fonts/inter.css, fonts at vendor/fonts/files/
# CSS uses relative url(./files/...) which resolves to vendor/fonts/files/
cp "$NM/@fontsource/inter/index.css" "$VENDOR/fonts/inter.css"
cp "$NM/@fontsource/inter/files/"*.woff2 "$VENDOR/fonts/files/" 2>/dev/null || true

# Fontsource JetBrains Mono
cp "$NM/@fontsource/jetbrains-mono/index.css" "$VENDOR/fonts/jetbrains-mono.css"
cp "$NM/@fontsource/jetbrains-mono/files/"*.woff2 "$VENDOR/fonts/files/" 2>/dev/null || true

# Clean up node_modules from public dir (not needed at runtime)
rm -rf "$PUBLIC/node_modules" "$PUBLIC/package.json" "$PUBLIC/package-lock.json"

echo "Vendor assets fetched OK"
