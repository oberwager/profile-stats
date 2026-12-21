FROM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS builder
ARG VERSION=dev
WORKDIR /build
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -buildvcs=false -trimpath \
    -ldflags "-w -s -extldflags '-static' -X 'main.Version=${VERSION}'" \
    -o profile-stats ./cmd/server
FROM scratch
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /build/profile-stats /profile-stats
USER 65534:65534
EXPOSE 8080
ENTRYPOINT ["/profile-stats"]
