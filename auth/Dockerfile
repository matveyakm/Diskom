FROM golang:1.26.4-alpine AS builder
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /forward-auth .

FROM alpine:3.20
RUN adduser -D -H -u 10001 app
COPY --from=builder /forward-auth /forward-auth
USER app
EXPOSE 8080
ENTRYPOINT ["/forward-auth"]
