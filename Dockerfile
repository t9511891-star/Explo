FROM --platform=$BUILDPLATFORM node:20-alpine AS ui-builder
ARG VERSION=dev
WORKDIR /app/src/web/frontend
COPY src/web/frontend/package*.json ./
RUN npm ci
COPY src/web/frontend/ ./
RUN VITE_VERSION=${VERSION} npm run build

FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS builder

# Set the working directory
WORKDIR /app

# Copy the Go source code into the container
COPY ./ .

# Copy the built React frontend into the embed path
COPY --from=ui-builder /app/src/web/dist ./src/web/dist

# Build the Go binary based on the target architecture
ARG TARGETARCH
ARG VERSION=dev
RUN go test ./...
RUN GOOS=linux GOARCH=$TARGETARCH go build -ldflags "-X explo/src/config.Version=${VERSION}" -o explo ./src/main/

FROM python:3.12-alpine

# Install runtime deps: libc compat, ffmpeg, yt-dlp, tzdata, shadow for user management, su-exec for user switching
RUN apk add --no-cache \
    libc6-compat \
    ffmpeg \
    tzdata \
    aubio \
    rsgain \
    shadow \
    su-exec \
    mariadb-client

# Install ytmusicapi in the container
RUN command -v aubiotrack && command -v rsgain
RUN pip install --no-cache-dir ytmusicapi==1.12.4 yt-dlp langdetect==1.0.9

# Create user to set PUID/PGID values
RUN useradd -ms /bin/sh explo

# Set working directory
WORKDIR /opt/explo/

# Copy entrypoint, binary, python helper
COPY ./docker/start.sh /start.sh
RUN sh -n /start.sh
COPY --from=builder /app/explo .
COPY src/downloader/youtube_music/search_ytmusic.py .
COPY src/discovery/recommendations_ytmusic.py .
COPY src/discovery/test_recommendations_ytmusic.py .
COPY src/downloader/youtube_music/test_search_ytmusic.py .

# Run the recommendation-filter tests as part of the image build.
RUN python3 -m unittest test_recommendations_ytmusic test_search_ytmusic && rm test_recommendations_ytmusic.py test_search_ytmusic.py

RUN chmod +x /start.sh ./explo


ENV WEB_ADDR=":7288"

EXPOSE 7288

CMD ["/start.sh"]
