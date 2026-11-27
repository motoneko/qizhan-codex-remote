FROM node:24-bookworm-slim AS web
WORKDIR /src
COPY package*.json tsconfig.json ./
RUN npm ci
COPY web ./web
COPY deploy/licenses.mjs ./deploy/licenses.mjs
RUN npm run build
FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY internal ./internal
COPY cmd ./cmd
COPY deploy ./deploy
COPY LICENSE THIRD_PARTY_NOTICES THIRD_PARTY_GO_LICENSES.txt ./
RUN go run ./cmd/package-clients --out /clients
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /relay ./cmd/relay && mkdir /data
FROM scratch
COPY --from=build /relay /relay
COPY --from=build /clients /clients
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build --chown=10001:10001 /data /data
COPY --from=web /src/web/dist /web
COPY LICENSE THIRD_PARTY_NOTICES THIRD_PARTY_GO_LICENSES.txt /licenses/
USER 10001:10001
ENV QIZHAN_LISTEN=0.0.0.0:8094 QIZHAN_WEB=/web QIZHAN_STATE=/data/state.json QIZHAN_DOWNLOADS=/clients
EXPOSE 8094
HEALTHCHECK --interval=30s --timeout=5s CMD ["/relay","healthcheck"]
ENTRYPOINT ["/relay"]
