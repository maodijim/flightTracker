FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS build
WORKDIR /src
RUN mkdir -m 1777 /restore-tmp
RUN mkdir -m 700 /tls
COPY go.mod go.sum ./
RUN go mod download
COPY *.go schema.sql airports.csv ./
COPY web ./web
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -o /tracker .

FROM scratch
COPY --from=build --chown=65532:65532 /tls /tls
ENV TLS_DIR=/tls
COPY --from=build --chown=65532:65532 /restore-tmp /tmp
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /tracker /tracker
USER 65532:65532
ENTRYPOINT ["/tracker"]
