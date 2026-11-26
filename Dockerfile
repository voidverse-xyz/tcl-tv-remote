FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod *.go ./
COPY static/ static/
RUN CGO_ENABLED=0 GOPROXY=off go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/tv-remote . \
    && mkdir /out/data && chown 10001:10001 /out/data && chmod 0700 /out/data

FROM scratch
COPY --from=build /out/tv-remote /tv-remote
COPY --from=build --chown=10001:10001 /out/data /data
USER 10001:10001
ENV DATA_DIR=/data PORT=8787
ENTRYPOINT ["/tv-remote"]
