# build stage
FROM golang:1.22-alpine AS build

WORKDIR /app
COPY go.mod ./
COPY main.go ./

# static binary, no cgo so it runs on scratch
RUN CGO_ENABLED=0 GOOS=linux go build -o rpm-service main.go

# final stage - just the binary
FROM alpine:3.19

RUN addgroup -S appgrp && adduser -S appuser -G appgrp
RUN apk add --no-cache curl

WORKDIR /app
COPY --from=build /app/rpm-service .

USER appuser
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD curl -f http://localhost:8080/health || exit 1

CMD ["./rpm-service"]
