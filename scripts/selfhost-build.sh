#!/usr/bin/env bash
# Build from a source checkout, then deploy with the target's existing settings.
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
source_dir="$(cd "${SELFHOST_SOURCE_DIR:-$ROOT_DIR}" && pwd -P)"
deploy_dir="$(cd "${SELFHOST_DEPLOY_DIR:-$source_dir}" && pwd -P)"
read -r -a compose_cmd <<<"${COMPOSE:-docker compose}"
compose_files=(-f docker-compose.selfhost.yml -f docker-compose.selfhost.build.yml)

case "${SELFHOST_MIRROR:-official}" in
  official) apk_default=https://dl-cdn.alpinelinux.org/alpine; go_default=https://proxy.golang.org,direct; npm_default=https://registry.npmjs.org ;;
  cn) apk_default=https://mirrors.aliyun.com/alpine; go_default=https://goproxy.cn,direct; npm_default=https://registry.npmmirror.com ;;
  *) echo 'SELFHOST_MIRROR must be official or cn' >&2; exit 2 ;;
esac
apk_mirror=${SELFHOST_APK_MIRROR:-$apk_default}
go_proxy=${SELFHOST_GOPROXY:-$go_default}
npm_registry=${SELFHOST_NPM_REGISTRY:-$npm_default}
network=${SELFHOST_BUILD_NETWORK:-default}
commit=${COMMIT:-$(git -C "$source_dir" rev-parse HEAD 2>/dev/null || printf unknown)}
version=${VERSION:-dev}
build_date=${DATE:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}
# Unique tags keep a failed build from replacing deployed images.
tag="build-$(date +%s)-$$"

cd "$deploy_dir"
for file in "${compose_files[1]}" "${compose_files[3]}"; do
  test -f "$file" || { echo "Missing deployment configuration: $deploy_dir/$file" >&2; exit 1; }
done
if [ ! -f .env ]; then
  if [ "$source_dir" != "$deploy_dir" ]; then
    echo "Missing existing deployment environment: $deploy_dir/.env" >&2; exit 1
  fi
  # Preserve the existing first-install behavior of make selfhost-build.
  umask 077
  jwt=$(openssl rand -hex 32)
  password=$(openssl rand -hex 24)
  vcs_key=$(openssl rand -base64 32)
  sed -e "s/^JWT_SECRET=.*/JWT_SECRET=$jwt/" \
      -e "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$password/" \
      -e "s#^MULTICA_VCS_SECRET_KEY=.*#MULTICA_VCS_SECRET_KEY=$vcs_key#" \
      -E -e "s#^(DATABASE_URL=postgres://[^:]+:)[^@]*(@.*)#\1$password\2#" \
      "$source_dir/.env.example" > .env
  export JWT_SECRET="$jwt" POSTGRES_PASSWORD="$password" MULTICA_VCS_SECRET_KEY="$vcs_key"
fi
# Validate before spending time building, without printing environment secrets.
"${compose_cmd[@]}" "${compose_files[@]}" config --quiet
images=$("${compose_cmd[@]}" "${compose_files[@]}" config --images)
for expected in multica-backend:dev multica-web:dev; do
  grep -Fxq "$expected" <<<"$images" || { echo "Deployment must use $expected" >&2; exit 1; }
done
printf '==> Building source %s at %s (mirrors=%s, network=%s)\n' "$source_dir" "$commit" "${SELFHOST_MIRROR:-official}" "$network"
docker build --progress=plain --network "$network" -f "$source_dir/Dockerfile" \
  --build-arg "APK_MIRROR=$apk_mirror" --build-arg "GO_PROXY=$go_proxy" \
  --build-arg "VERSION=$version" --build-arg "COMMIT=$commit" --build-arg "DATE=$build_date" \
  --label "org.opencontainers.image.revision=$commit" -t "multica-backend:$tag" "$source_dir"
docker build --progress=plain --network "$network" -f "$source_dir/Dockerfile.web" \
  --build-arg "APK_MIRROR=$apk_mirror" --build-arg "NPM_REGISTRY=$npm_registry" \
  --build-arg "NEXT_PUBLIC_APP_VERSION=$version" \
  --label "org.opencontainers.image.revision=$commit" -t "multica-web:$tag" "$source_dir"

# Both builds must succeed before changing either deployment tag.
for image in multica-backend multica-web; do
  if docker image inspect "$image:dev" >/dev/null 2>&1; then
    docker tag "$image:dev" "$image:previous"
  fi
  docker tag "$image:$tag" "$image:dev"
done
printf '==> Deploying with %s\n' "$deploy_dir"
if [ "$source_dir" = "$deploy_dir" ]; then
  "${compose_cmd[@]}" "${compose_files[@]}" up -d --no-build backend frontend
else
  "${compose_cmd[@]}" "${compose_files[@]}" up -d --force-recreate --no-deps --no-build --pull never backend frontend
fi
SELFHOST_DEPLOY_DIR="$deploy_dir" bash "$ROOT_DIR/scripts/selfhost-wait.sh" build
printf '==> Deployed source commit: %s\n' "$commit"
