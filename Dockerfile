FROM golang:1.26.2 AS builder

WORKDIR /src
COPY go.mod ./
COPY cmd/peg/ ./cmd/peg/
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o peg ./cmd/peg

FROM gcr.io/distroless/static-debian13

COPY --from=builder /src/peg /peg

EXPOSE 9999
VOLUME /data

ENTRYPOINT ["/peg", "-o", "/data", "-H", "X-Forwarded-For"]
