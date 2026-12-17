# The build runs on the build platform and cross-compiles: no emulation.
# The command line is the one that every build of esror uses (see tools/ci/check_build.py).
FROM --platform=$BUILDPLATFORM golang:1.26.12@sha256:5f240956f965ebed294243ca174e775f8357e25d3a7bce8923d69c0909b08f7f AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG COMMIT=unknown
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -buildvcs=false \
    -ldflags="-s -w -X main.version=$VERSION -X main.commit=$COMMIT" -o /out/esror ./cmd/esror

# The program alone, for tools/release/release.py: it exports this stage and compares it with the archive.
FROM scratch AS bin
COPY --from=build /out/esror /esror

# Nothing but the program and the CA certificates (the webhook is usually https).
FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/esror /esror
USER 65532:65532
EXPOSE 9201
ENTRYPOINT ["/esror"]
