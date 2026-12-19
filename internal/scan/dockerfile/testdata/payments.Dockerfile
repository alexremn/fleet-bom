# syntax=docker/dockerfile:1.7
# escape=\

ARG NODE_VERSION=26.1.0 ALPINE_VERSION=3.20
ARG NODE_TAG=${NODE_VERSION}-alpine${ALPINE_VERSION}
ARG REGISTRY
ARG GO_VERSION=1.26.3

FROM --platform=$BUILDPLATFORM node:${NODE_TAG} AS deps
WORKDIR /app
COPY package.json package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci

FROM deps AS build
COPY . .
RUN npm run build

FROM --platform=$BUILDPLATFORM ${REGISTRY}/golang:${GO_VERSION} AS tools
ARG TARGETARCH
RUN GOARCH=$TARGETARCH go build -o /tool ./cmd/tool

FROM alpine:3.20 AS runtime
ARG NODE_VERSION
ARG NODE_PKG=${NODE_VERSION}-r0
# The process manager needs python3.
RUN set -eux; \
    # nodejs comes from the community repository
    apk add --no-cache \
        --repository https://dl-cdn.alpinelinux.org/alpine/edge/community \
        tini \
        nodejs=${NODE_PKG} \
    ; \
    apk add --no-cache --virtual .build-deps \
        python3 \
        g++
COPY --from=build /app/dist /app
COPY --from=1 /app/package.json /app/
COPY --from=tools /tool /usr/local/bin/tool
COPY --from=ghcr.io/grpc-ecosystem/grpc-health-probe:v0.4.28 /ko-app/grpc-health-probe /bin/
CMD ["node", "/app/server.js"]

FROM scratch AS export
COPY --from=runtime /app /
