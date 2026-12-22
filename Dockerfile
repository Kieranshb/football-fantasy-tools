FROM node:24-alpine AS ui
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-fund --no-audit
COPY web .
RUN npm run build

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /src/internal/web/dist internal/web/dist
RUN CGO_ENABLED=0 go build -trimpath -o /server ./cmd/server

FROM alpine:3
RUN apk add --no-cache ca-certificates && adduser -D app
USER app
COPY --from=build /server /server
ENV ADDR=0.0.0.0:8080
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=40s CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/server"]
