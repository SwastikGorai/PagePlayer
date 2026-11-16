#!/bin/sh
set -eu
url=${PUBLIC_BASE_URL:?set PUBLIC_BASE_URL to the address of the running service, for example https://audio.example.com}
url=${url%/}
printf '/app %s/app/ 302\n/app/* %s/app/:splat 302\n' "$url" "$url" > "$(dirname "$0")/../../web/site/_redirects"
