# make image reads GO_VERSION from go.mod.
ARG GO_VERSION=1.27.5
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-bookworm AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY Makefile ./
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG COMMIT=unknown
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH make build VERSION="$VERSION" COMMIT="$COMMIT"
RUN install -d -m 0700 -o 65532 -g 65532 /session

FROM gcr.io/distroless/static-debian13:nonroot@sha256:25ac8f0c3b2334a9eb05452266bd4697864a8c8ef0ef71e5e6480d7f92868329

ARG VERSION=dev
ARG COMMIT=unknown
LABEL org.opencontainers.image.source="https://github.com/imbpp123/ai-apartbot" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.revision="$COMMIT"

COPY --from=build /src/bin/apartbot /usr/local/bin/apartbot
COPY --from=build /src/bin/migrate /usr/local/bin/migrate
COPY --from=build --chown=65532:65532 /session /var/lib/wohnzilla/telegram

USER 65532:65532
ENV TELEGRAM_SESSION_PATH=/var/lib/wohnzilla/telegram/account.json
ENTRYPOINT ["/usr/local/bin/apartbot"]
