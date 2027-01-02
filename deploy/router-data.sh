#!/usr/bin/env bash
# Builds the router's road data and copies it onto the router's volume.
#
#   ./router-data.sh europe/germany/berlin europe/germany/brandenburg
#   NAMESPACE=cars ./router-data.sh canada/alberta
#
# Regions are paths under https://download.geofabrik.de/, as on that page:
# a continent, a country, a state. Without a continent first, north-america/
# is put in front. Needs docker and kubectl, and free memory for the build:
# two US states took about 9 GB, a large country takes several times that.
set -euo pipefail

regions=("$@")
[ ${#regions[@]} -gt 0 ] || { echo "usage: $0 REGION..., such as europe/denmark or us/washington" >&2; exit 2; }
ns=${NAMESPACE:-tesla-dash}
osrm=ghcr.io/project-osrm/osrm-backend:v26.11.0-debian@sha256:e1929ae2818226284d7ef007329098a30851c11528ab3712bc9c8d68da78278b
work=${ROUTER_WORK:-$HOME/.cache/tesla-dash-router}
mkdir -p "$work"

# A finished build still here means an earlier copy was interrupted, and is
# used as it is.
if [ ! -f "$work/region.osrm.properties" ]; then
  files=()
  for r in "${regions[@]}"; do
    case $r in
      africa* | antarctica | asia* | australia-oceania* | central-america* | europe* | north-america* | russia* | south-america*) ;;
      *) r=north-america/$r ;;
    esac
    # Two countries can have a region of the same name, so the whole path
    # names the file.
    f=${r//\//-}.osm.pbf
    curl -sSfL -o "$work/$f" "https://download.geofabrik.de/$r-latest.osm.pbf"
    files+=("$f")
  done
  docker run --rm -v "$work:/data" -w /data public.ecr.aws/docker/library/debian:stable-slim sh -c \
    "apt-get update -qq >/dev/null && apt-get install -y -qq osmium-tool >/dev/null && osmium merge ${files[*]} -o region.osm.pbf --overwrite"
  docker run --rm -v "$work:/data" "$osrm" sh -c \
    'osrm-extract -p /opt/car.lua /data/region.osm.pbf && osrm-partition /data/region.osrm && osrm-customize /data/region.osrm'
fi

# The router mounts its volume read-only, so the copy goes through a helper
# pod on the same node, which is where the volume is attached. The router
# answers from memory and keeps serving the old roads until the restart; the
# volume has no room for two sets, which is why the old one goes first.
node=$(kubectl -n "$ns" get pod -l app=tesla-dash-router -o jsonpath='{.items[0].spec.nodeName}')
kubectl -n "$ns" delete pod tesla-dash-router-copy --ignore-not-found
kubectl -n "$ns" run tesla-dash-router-copy --image="$osrm" --restart=Never --overrides="$(cat <<JSON
{"spec":{"nodeName":"$node","securityContext":{"runAsNonRoot":true,"runAsUser":65532,"fsGroup":65532},
 "containers":[{"name":"copy","image":"$osrm","command":["tail","-f","/dev/null"],
  "securityContext":{"allowPrivilegeEscalation":false,"capabilities":{"drop":["ALL"]}},
  "resources":{"requests":{"cpu":"10m","memory":"64Mi"},"limits":{"cpu":"1","memory":"512Mi"}},
  "volumeMounts":[{"name":"data","mountPath":"/data"}]}],
 "volumes":[{"name":"data","persistentVolumeClaim":{"claimName":"tesla-dash-router"}}]}}
JSON
)"
trap 'kubectl -n "$ns" delete pod tesla-dash-router-copy --ignore-not-found --wait=false' EXIT
kubectl -n "$ns" wait pod/tesla-dash-router-copy --for=condition=Ready --timeout=120s
kubectl -n "$ns" exec tesla-dash-router-copy -- find /data -maxdepth 1 -type f -delete
(cd "$work" && tar -cf - region.osrm*) | kubectl -n "$ns" exec -i tesla-dash-router-copy -- tar -C /data -xf -
kubectl -n "$ns" delete pod tesla-dash-router-copy
trap - EXIT
kubectl -n "$ns" rollout restart deploy/tesla-dash-router
kubectl -n "$ns" rollout status deploy/tesla-dash-router --timeout=300s
docker run --rm -v "$work:/data" public.ecr.aws/docker/library/debian:stable-slim sh -c 'rm -rf /data/*'
