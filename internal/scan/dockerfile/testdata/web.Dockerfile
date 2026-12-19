# syntax=docker/dockerfile:1
FROM node:24.11.0-bookworm-slim AS assets
RUN npm ci && npm run build

FROM debian:bookworm-slim
ENV PHP_VERSION=8.2 \
    DEBIAN_FRONTEND=noninteractive
RUN <<EOT
set -e
apt-get update
apt-get -o Acquire::Retries=3 install -y --no-install-recommends \
  nginx \
  php${PHP_VERSION}-fpm \
  php${PHP_VERSION}-redis=5.3.7+4.3.0-3
apt-get install -y -t bookworm-backports nodejs=1:26.3.0-1nodesource1
rm -rf /var/lib/apt/lists/*
EOT
COPY --from=assets /app/public /var/www/public
COPY --from=composer:2.8 /usr/bin/composer /usr/local/bin/composer
