# S4 Bütünlük Denetimi Konteyneri (ADR-27..31, ADR-41).
#
# `docker-compose.yml` içindeki `integrity` servisi `profiles: ["integrity"]` ile
# işaretlidir: varsayılan `docker compose up`'a dahil olmaz, profil ile çağrılır.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/integrity ./cmd/integrity

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=build /out/integrity /usr/local/bin/integrity
ENTRYPOINT ["/usr/local/bin/integrity"]

