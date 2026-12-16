# ---- build ----
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/employee-sync ./cmd/server

# ---- run ----
FROM alpine:3.21
RUN apk add --no-cache ca-certificates \
 && adduser -D -H -u 10001 app
COPY --from=build /out/employee-sync /usr/local/bin/employee-sync
USER app
ENV TZ=Asia/Bangkok HTTP_PORT=8080
EXPOSE 8080
HEALTHCHECK --interval=1m --timeout=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/api/health >/dev/null || exit 1
ENTRYPOINT ["employee-sync"]
