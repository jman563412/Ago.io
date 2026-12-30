#!/usr/bin/env bash
set -euo pipefail

image=ghcr.io/jman563412/agoio:latest

start() {
    docker rm -f agoio || true
    docker run -d --name agoio --restart unless-stopped \
        -p 127.0.0.1:8090:8090 \
        -v /root/agoio-data:/data -e DB_PATH=/data/agoio.db \
        --env-file /root/agoio.env "$1"
}

healthy() {
    for _ in {1..10}; do
        curl -fs -m 2 -o /dev/null http://127.0.0.1:8090/top-scores && return 0
        sleep 1
    done
    return 1
}

docker pull "$image"
docker tag "$(docker inspect -f '{{.Image}}' agoio)" agoio:prev

if start "$image" && healthy; then
    docker image prune -f
else
    echo "New image failed, reverting to agoio:prev"
    start agoio:prev
    exit 1
fi
