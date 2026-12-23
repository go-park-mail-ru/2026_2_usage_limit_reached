FROM golang:1.26-alpine AS builder

RUN apk add --no-cache ca-certificates git

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -o /out/notification ./cmd/notification

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D notification

WORKDIR /app

COPY --from=builder --chown=notification:notification /out/notification /app/notification

USER notification
ENTRYPOINT ["/app/notification"]
