# Release image for the production stack (.deploy/prod/docker-compose.yaml).
FROM golang:1.27.5-alpine3.25 AS build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/chatisimo ./cmd/chatisimo

FROM alpine:3.25.0
LABEL org.opencontainers.image.source="https://github.com/codigos-cruzados/chatisimo"
COPY --from=build /out/chatisimo /usr/local/bin/chatisimo
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/chatisimo"]
CMD ["run"]
