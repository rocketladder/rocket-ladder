FROM golang:1.25.5 AS build
WORKDIR /src
COPY sources/go.mod sources/go.sum ./
RUN go mod download
COPY sources/ ./
RUN CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags="-s -w" -o /ladder . && mkdir -p /state && touch /state/.keep

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /ladder /ladder
COPY --from=build --chown=65532:65532 /state/ /data/
ENTRYPOINT ["/ladder", "-listen", "0.0.0.0:8765", "-data", "/data"]
