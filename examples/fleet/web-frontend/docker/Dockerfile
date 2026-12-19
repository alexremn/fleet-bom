# Build from the repository root: docker build -f docker/Dockerfile .
FROM node:24.11.0-alpine AS assets
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY assets ./assets
RUN npm run build

FROM php:8.2-fpm-alpine
# The server-side renderer calls node at run time.
RUN apk add --no-cache nodejs=26.3.0-r0 icu-libs
RUN apk add --no-cache --virtual .build-deps $PHPIZE_DEPS icu-dev \
    && docker-php-ext-install intl opcache pdo_mysql \
    && apk del .build-deps
COPY --from=composer:2 /usr/bin/composer /usr/bin/composer
WORKDIR /var/www/html
COPY composer.json composer.lock ./
RUN composer install --no-dev --no-interaction --no-scripts --prefer-dist
COPY . .
COPY --from=assets /app/public/build ./public/build
USER www-data
