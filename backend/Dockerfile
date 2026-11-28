# syntax=docker/dockerfile:1.7

FROM node:20-alpine AS vendor
WORKDIR /src
COPY public/package.json ./
RUN --mount=type=cache,target=/root/.npm \
    npm install && \
    mkdir -p vendor/js vendor/css vendor/webfonts vendor/fonts/files && \
    cp node_modules/htmx.org/dist/htmx.min.js vendor/js/ && \
    cp node_modules/htmx.org/dist/ext/ws.js vendor/js/htmx-ws.js && \
    cp node_modules/alpinejs/dist/cdn.min.js vendor/js/alpine.min.js && \
    cp node_modules/chart.js/dist/chart.umd.js vendor/js/chart.umd.min.js && \
    cp node_modules/@fortawesome/fontawesome-free/css/all.min.css vendor/css/ ; \
    cp node_modules/@fortawesome/fontawesome-free/webfonts/*.woff2 vendor/webfonts/ ; \
    cp node_modules/@fortawesome/fontawesome-free/webfonts/*.ttf vendor/webfonts/ ; \
    cp node_modules/@fontsource/jetbrains-mono/index.css vendor/fonts/jetbrains-mono.css ; \
    cp node_modules/@fontsource/jetbrains-mono/files/*.woff2 vendor/fonts/files/ 2>/dev/null ; \
    rm -rf node_modules package.json package-lock.json && \
    echo "Vendor assets fetched OK"

FROM golang:1.26-alpine AS builder

WORKDIR /src

# APP_VERSION được NHÚNG vào binary (`-X`) chứ không chỉ đọc từ biến môi trường lúc
# chạy: biến môi trường mất khi ai đó `docker compose up` mà quên export, và /health
# sẽ khai "dev" cho một bản thật — đúng cái bẫy đã gặp 31/10/2026.
ARG APP_VERSION=dev

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY cmd ./cmd
COPY internal ./internal
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build \
    -ldflags "-X cohere-stt-backend/internal/database.AppVersion=${APP_VERSION}" \
    -o /out/enotebook-backend ./cmd/main.go

FROM alpine:3.20

WORKDIR /app

RUN adduser -D -H appuser \
    && mkdir -p /app/data /app/uploads \
    && chown -R appuser:appuser /app/data /app/uploads

COPY --from=builder /out/enotebook-backend /app/enotebook-backend
COPY public/index.html /app/public/index.html
COPY public/static /app/public/static
COPY public/audio_processor_worklet.js /app/public/audio_processor_worklet.js
COPY public/bg-login.jpg /app/public/bg-login.jpg
COPY --from=vendor /src/vendor /app/public/vendor

# Custom brand assets (Be Vietnam Pro, logos)
COPY public/vendor/fonts/be-vietnam-pro.css /app/public/vendor/fonts/be-vietnam-pro.css
COPY public/vendor/fonts/bevietnampro-*.woff2 /app/public/vendor/fonts/
COPY public/vendor/img /app/public/vendor/img

ENV SERVER_HOST=0.0.0.0
ENV PORT=8080
ENV DATABASE_PATH=/app/data/enotebook.db
ENV UPLOAD_DIR=/app/uploads

EXPOSE 8080

USER appuser

CMD ["/app/enotebook-backend"]
