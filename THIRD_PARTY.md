# Third-party software and data

Bundled in this repository, under `web/`:

| What | Where | License |
|---|---|---|
| MapLibre GL JS 5.24.2 | `web/vendor/maplibre-gl.js`, `.css` | BSD-3-Clause, `web/vendor/maplibre-gl.LICENSE.txt` |
| Protomaps basemaps styles | `web/vendor/basemaps.js` | BSD-3-Clause, `web/vendor/basemaps.LICENSE.md` |
| Protomaps basemaps sprites | `web/sprites/` | CC0-1.0 |
| Noto Sans (map labels) | `web/fonts/` | SIL Open Font License 1.1, `web/fonts/OFL.txt` |
| Inter, Space Grotesk, JetBrains Mono | `web/uifonts/` | SIL Open Font License 1.1, an `.OFL.txt` file beside each font |

Under `demo/`:

| What | Where | License |
|---|---|---|
| Routes around Seattle for the demo, from OpenStreetMap through OSRM | `demo/routes.json` | ODbL |

Go modules compiled into the program and the released image, most of them through
go-pmtiles, by the license files they carry. `go.mod` has their versions:

| License | Modules |
|---|---|
| Apache-2.0 | `buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go`, `cel.dev/expr`, `cloud.google.com/go`, `cloud.google.com/go/auth`, `cloud.google.com/go/auth/oauth2adapt`, `cloud.google.com/go/compute/metadata`, `cloud.google.com/go/iam`, `cloud.google.com/go/monitoring`, `cloud.google.com/go/storage`, `github.com/GoogleCloudPlatform/opentelemetry-operations-go/exporter/metric`, `github.com/GoogleCloudPlatform/opentelemetry-operations-go/internal/resourcemapping`, `github.com/aws/aws-sdk-go-v2`, `github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream`, `github.com/aws/aws-sdk-go-v2/internal/configsources`, `github.com/aws/aws-sdk-go-v2/internal/endpoints/v2`, `github.com/aws/aws-sdk-go-v2/internal/v4a`, `github.com/aws/aws-sdk-go-v2/service/internal/accept-encoding`, `github.com/aws/aws-sdk-go-v2/service/internal/checksum`, `github.com/aws/aws-sdk-go-v2/service/internal/presigned-url`, `github.com/aws/aws-sdk-go-v2/service/internal/s3shared`, `github.com/aws/aws-sdk-go-v2/service/s3`, `github.com/aws/smithy-go`, `github.com/cncf/xds/go`, `github.com/envoyproxy/go-control-plane/envoy`, `github.com/envoyproxy/protoc-gen-validate`, `github.com/go-jose/go-jose/v4`, `github.com/go-logr/logr`, `github.com/go-logr/stdr`, `github.com/google/flatbuffers`, `github.com/google/s2a-go`, `github.com/googleapis/enterprise-certificate-proxy`, `github.com/prometheus/client_golang`, `github.com/prometheus/client_model`, `github.com/prometheus/common`, `github.com/prometheus/procfs`, `github.com/spiffe/go-spiffe/v2`, `go.mongodb.org/mongo-driver/v2`, `go.opentelemetry.io/auto/sdk`, `gocloud.dev`, `google.golang.org/genproto`, `google.golang.org/genproto/googleapis/api`, `google.golang.org/genproto/googleapis/rpc`, `google.golang.org/grpc` |
| Apache-2.0 and BSD-3-Clause | `github.com/RoaringBitmap/roaring`, `github.com/apache/arrow-go/v18`, `go.opentelemetry.io/contrib/detectors/gcp`, `go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc`, `go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp`, `go.opentelemetry.io/otel`, `go.opentelemetry.io/otel/log`, `go.opentelemetry.io/otel/metric`, `go.opentelemetry.io/otel/sdk`, `go.opentelemetry.io/otel/sdk/metric`, `go.opentelemetry.io/otel/trace` |
| Apache-2.0 and BSD-3-Clause and MIT | `github.com/klauspost/compress` |
| BSD-2-Clause | `github.com/gorilla/websocket`, `github.com/zeebo/xxh3` |
| BSD-2-Clause and BSD-3-Clause | `github.com/pierrec/lz4/v4` |
| BSD-3-Clause | `github.com/bits-and-blooms/bitset`, `github.com/google/uuid`, `github.com/googleapis/gax-go/v2`, `github.com/munnerz/goautoneg`, `github.com/protomaps/go-pmtiles`, `github.com/remyoudompheng/bigfft`, `golang.org/x/crypto`, `golang.org/x/exp`, `golang.org/x/net`, `golang.org/x/oauth2`, `golang.org/x/sync`, `golang.org/x/sys`, `golang.org/x/term`, `golang.org/x/text`, `golang.org/x/time`, `golang.org/x/xerrors`, `google.golang.org/api`, `google.golang.org/protobuf`, `modernc.org/mathutil`, `modernc.org/memory` |
| BSD-3-Clause and MIT | `modernc.org/libc` |
| BSD-3-Clause, with parts under other terms | `modernc.org/sqlite` |
| EPL-2.0 or EDL-1.0 | `github.com/eclipse/paho.mqtt.golang` |
| ISC | `zombiezen.com/go/sqlite` |
| MIT | `github.com/Azure/azure-sdk-for-go/sdk/azcore`, `github.com/Azure/azure-sdk-for-go/sdk/internal`, `github.com/Azure/azure-sdk-for-go/sdk/storage/azblob`, `github.com/Azure/azure-sdk-for-go/sdk/storage/internal`, `github.com/beorn7/perks`, `github.com/cespare/xxhash/v2`, `github.com/dustin/go-humanize`, `github.com/felixge/httpsnoop`, `github.com/goccy/go-json`, `github.com/jackc/pgpassfile`, `github.com/jackc/pgservicefile`, `github.com/jackc/pgx/v5`, `github.com/jackc/puddle/v2`, `github.com/mitchellh/colorstring`, `github.com/pandatix/go-abnf`, `github.com/paulmach/orb`, `github.com/rivo/uniseg`, `github.com/rs/cors`, `github.com/schollz/progressbar/v3` |

Downloaded or run at your site, not included here:

| What | Used for | License |
|---|---|---|
| Protomaps map tiles (OpenStreetMap data) | The map | ODbL |
| Photon with its OpenStreetMap index | Addresses and towns | Apache-2.0 (software), ODbL (data) |
| OSRM with Geofabrik extracts | Routes and drive times | BSD-2-Clause (software), ODbL (data) |
| Overture Maps places | Businesses | CDLA-Permissive-2.0, with some sources under other terms; see overturemaps.org |
| Tesla vehicle-command proxy | Signing commands | Apache-2.0 |

Map data © OpenStreetMap contributors.
