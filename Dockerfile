# syntax=docker/dockerfile:1

# ---------- Stage 1: build the frontend ----------
FROM node:22-alpine AS frontend
WORKDIR /app/frontend
# ensure devDependencies (typescript, vite) are installed
ENV NODE_ENV=development
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --include=dev
COPY frontend/ ./
RUN npm run build

# ---------- Stage 2: build the self-contained Go binary ----------
FROM golang:1.25-alpine AS backend
WORKDIR /src
COPY backend/ ./
# replace the placeholder dist with the freshly built one
RUN rm -rf web/dist
COPY --from=frontend /app/frontend/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /flood-server ./cmd/server

# ---------- Stage 3: minimal runtime ----------
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 app
COPY --from=backend /flood-server /flood-server
USER app
ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["/flood-server"]
