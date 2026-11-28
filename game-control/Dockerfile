FROM golang:1.27-alpine AS build
RUN apk add --no-cache ca-certificates
WORKDIR /src
COPY go.mod go.sum ./
COPY --from=dot-yes-framework . /dot-yes-framework/
RUN go mod download
COPY . .
RUN go test ./...
RUN CGO_ENABLED=0 go build -trimpath -o /game-control ./game-control

FROM scratch
WORKDIR /app
COPY --from=build /game-control /app/game-control
COPY --from=build /src/.run/config.yaml /app/.run/config.yaml
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
USER 65532:65532
EXPOSE 8090
ENTRYPOINT ["/app/game-control"]
