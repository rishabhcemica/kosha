# syntax=docker/dockerfile:1.7

FROM golang:1.25-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/kosha ./cmd/kosha

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 kosha
USER kosha
COPY --from=build /out/kosha /usr/local/bin/kosha
ENTRYPOINT ["/usr/local/bin/kosha"]
