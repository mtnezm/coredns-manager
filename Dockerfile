# syntax=docker/dockerfile:1
# UI (Svelte) -> embedded into a static Go binary -> distroless.

FROM --platform=$BUILDPLATFORM node:25-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-fund --no-audit
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS go
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /web/build ./web/build
# tests run in the build: a failing test fails the image
RUN CGO_ENABLED=0 go test ./... \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/coredns-manager ./cmd/coredns-manager

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=go /out/coredns-manager /coredns-manager
USER 65532:65532
EXPOSE 8080
VOLUME /data
ENTRYPOINT ["/coredns-manager"]
CMD ["-config", "/etc/coredns-manager/config.yaml"]
