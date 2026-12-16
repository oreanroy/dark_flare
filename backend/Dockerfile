FROM golang:1.24-bookworm AS build
WORKDIR /src
ENV GOTOOLCHAIN=auto
COPY go.mod go.sum ./
COPY harness/tools/go.mod harness/tools/go.mod
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/server ./cmd/server
RUN CGO_ENABLED=0 go build -o /out/pipeline ./cmd/pipeline

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates wget \
	&& rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=build /out/server /app/server
COPY --from=build /out/pipeline /app/pipeline
COPY harness/prompts /app/prompts
EXPOSE 8080
ENV PORT=8080
ENV DATABASE_PATH=/data/darkflare.db
ENV HARNESS_PROMPTS=/app/prompts
ENV REDIS_URL=redis://127.0.0.1:6379
VOLUME ["/data"]
HEALTHCHECK --interval=15s --timeout=3s --retries=5 CMD wget -qO- http://127.0.0.1:8080/health || exit 1
CMD ["/app/server"]
