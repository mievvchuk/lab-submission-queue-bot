# Go-сервер разом із зібраним Mini App. Чинна Python-версія запускається через Procfile і цей файл не використовує.
FROM node:22-alpine AS web
WORKDIR /src/mini-app
COPY mini-app/package.json mini-app/package-lock.json ./
RUN npm ci
COPY mini-app/ ./
RUN npm run build

FROM golang:1.27.5-alpine AS build
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/server ./cmd/migrate

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/ ./
COPY --from=web /src/mini-app/dist ./web
EXPOSE 8080
ENTRYPOINT ["/app/server"]
