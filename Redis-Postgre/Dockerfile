FROM golang:alpine AS builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY main.go ./
RUN go build -o bench-app main.go

FROM alpine:latest
WORKDIR /app
COPY --from=builder /app/bench-app .

EXPOSE 8080
CMD ["./bench-app"]