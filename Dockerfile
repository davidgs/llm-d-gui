# Build frontend
FROM node:20-alpine AS frontend
WORKDIR /app/web
COPY web/package.json web/package-lock.json* ./
RUN npm install
COPY web/ .
RUN npm run build

# Build backend
FROM golang:1.22-alpine AS backend
WORKDIR /app
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /llm-d-gui ./cmd/server

# Final image
FROM alpine:3.20
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=backend /llm-d-gui /app/llm-d-gui
COPY --from=frontend /app/web/dist /app/web/dist
COPY presets/ /app/presets/
COPY bootstrap/ /app/bootstrap/
ENV WEB_DIST_DIR=/app/web/dist
ENV PRESETS_DIR=/app/presets/v1
ENV BOOTSTRAP_VERSIONS_FILE=/app/bootstrap/versions.yaml
ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["/app/llm-d-gui"]
