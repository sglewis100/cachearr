FROM --platform=$BUILDPLATFORM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm test && npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /cachearr ./cmd/cachearr

# Debian, because NVIDIA's driver files don't work on Alpine. Jellyfin's FFmpeg brings the Intel and AMD drivers.
FROM debian:trixie-slim
ADD --chmod=644 https://repo.jellyfin.org/jellyfin_team.gpg.key /etc/apt/keyrings/jellyfin.asc
RUN apt-get update -q && apt-get install -yq --no-install-recommends ca-certificates tzdata \
 && echo "deb [signed-by=/etc/apt/keyrings/jellyfin.asc] https://repo.jellyfin.org/debian trixie main" > /etc/apt/sources.list.d/jellyfin.list \
 && apt-get update -q && apt-get install -yq --no-install-recommends jellyfin-ffmpeg7 \
 && rm -rf /var/lib/apt/lists/* && mkdir /data && chown 1000:1000 /data
ENV PATH=/usr/lib/jellyfin-ffmpeg:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
COPY --from=build /cachearr /usr/local/bin/cachearr
COPY LICENSE /usr/share/licenses/cachearr/LICENSE
USER 1000:1000
VOLUME /data
EXPOSE 8484
HEALTHCHECK --interval=30s --timeout=6s --start-period=20s CMD ["cachearr", "healthcheck"]
ENTRYPOINT ["cachearr"]
