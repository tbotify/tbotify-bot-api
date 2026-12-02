FROM golang:1.26-alpine AS build
WORKDIR /src
COPY common ./common
COPY migrations ./migrations
WORKDIR /src/migrations
RUN CGO_ENABLED=0 go build -o /out/migrate ./cmd

FROM alpine:3.20
COPY --from=build /out/migrate /migrate
ENTRYPOINT ["/migrate"]