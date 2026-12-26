# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY internal/ internal/
COPY cmd/legato/ cmd/legato/
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -mod=readonly \
    -trimpath -buildvcs=false -ldflags="-s -w -buildid= -X main.version=$VERSION" \
    -o /out/legato ./cmd/legato

FROM scratch
ARG VERSION=dev
ARG REVISION
LABEL org.opencontainers.image.source="https://github.com/Richyyyyyyyyy/legato-gateway" \
      org.opencontainers.image.licenses="AGPL-3.0-only" \
      org.opencontainers.image.title="Legato Gateway" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.revision="$REVISION"
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/legato /legato
COPY LICENSE /LICENSE
COPY PLUGIN-EXCEPTION.md THIRD-PARTY-NOTICES.txt /
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/legato"]
CMD ["serve", "-listen", ":8080"]
