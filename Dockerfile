# Backend OrbitFlow: build api/scheduler/worker + loadtest/chaos từ cùng một module Go.
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/scheduler ./cmd/scheduler \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/worker ./cmd/worker \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/loadtest ./cmd/loadtest \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/chaos ./cmd/chaos

FROM alpine:3.20
RUN apk add --no-cache ca-certificates wget \
 && addgroup -S orbit && adduser -S orbit -G orbit
WORKDIR /app
COPY --from=build /out/api /out/scheduler /out/worker /out/loadtest /out/chaos /app/
USER orbit
EXPOSE 8080
CMD ["/app/api"]
