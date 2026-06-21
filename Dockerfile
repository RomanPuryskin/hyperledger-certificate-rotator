# Dockerfile
# Многоэтапная сборка — минимальный финальный образ
FROM golang:1.21-alpine AS builder

WORKDIR /workspace

# Кэшируем зависимости отдельным слоем
COPY go.mod go.sum ./
RUN go mod download

# Копируем исходники
COPY main.go main.go
COPY api/ api/
COPY controllers/ controllers/
COPY internal/ internal/

# Собираем статически слинкованный бинарь
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -ldflags="-w -s" \
    -o manager .

# Финальный образ — минимальный
FROM gcr.io/distroless/static:nonroot

WORKDIR /
COPY --from=builder /workspace/manager .
USER 65532:65532

ENTRYPOINT ["/manager"]
