# build stage
FROM golang:1.22-alpine AS build

WORKDIR /app
COPY go.mod ./
COPY main.go ./

RUN CGO_ENABLED=0 GOOS=linux go build -o wearable-sim main.go

# final stage
FROM alpine:3.19

RUN addgroup -S appgrp && adduser -S appuser -G appgrp

WORKDIR /app
COPY --from=build /app/wearable-sim .

USER appuser

# no real health endpoint here, its just a background loop
# checking the process is alive is good enough
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD pgrep wearable-sim || exit 1

CMD ["./wearable-sim"]
