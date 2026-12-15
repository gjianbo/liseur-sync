FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG REVISION=unknown
# templ is a pinned tool dependency in go.mod, so the generator cannot
# drift between an image built today and one built next month.
RUN go tool templ generate ./internal/webui/ \
 && CGO_ENABLED=0 go build -trimpath \
      -ldflags="-s -w \
        -X github.com/chmouel/liseur-sync/internal/buildinfo.Version=${VERSION} \
        -X github.com/chmouel/liseur-sync/internal/buildinfo.Revision=${REVISION}" \
      -o /out/liseur-sync ./cmd/liseur-sync

FROM scratch
# non-root; tzdata is embedded in the binary (time/tzdata)
USER 65532:65532
ENV LISEUR_CACHE_DIR=/data/cache
COPY --from=build /out/liseur-sync /liseur-sync
EXPOSE 8585
ENTRYPOINT ["/liseur-sync"]
CMD ["serve", "-config", "/data/liseur-sync.toml"]
