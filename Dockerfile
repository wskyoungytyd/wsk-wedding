# 웨딩 일정 서비스 (Go 서버 = 화면 파일 + API) — Fly.io 배포용
FROM golang:1.25-alpine AS build
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/*.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /wedding .

FROM alpine:3.22
ARG BUILD_TAG=""
RUN apk add --no-cache ca-certificates tzdata && adduser -D -H app
WORKDIR /app
COPY --from=build /wedding /app/wedding
COPY web /app/web
ENV APP_ENV=production PORT=8080 SITE_DIR=/app/web TZ=Asia/Seoul BUILD_TAG=${BUILD_TAG}
USER app
EXPOSE 8080
CMD ["/app/wedding"]
