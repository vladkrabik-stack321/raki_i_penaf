# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/raki-v-pene .

FROM alpine:3.23
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S app \
    && adduser -S -G app -h /app app \
    && mkdir -p /app/data /app/uploads /app/backups \
    && chown -R app:app /app
ENV TZ=Asia/Yekaterinburg
WORKDIR /app
COPY --from=build /out/raki-v-pene /app/raki-v-pene
COPY data/menu_seed.json /app/seed/menu_seed.json
ENV SEED_FILE=/app/seed/menu_seed.json
USER app
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8080/api/v1/health >/dev/null || exit 1
CMD ["/app/raki-v-pene"]
