

---

<!-- agentguard:skill:aws -->

# AWS

## Account structure
- Separate AWS accounts per environment (dev, staging, prod). Never share prod account
- AWS Organizations with SCPs for org-wide guardrails. Control Tower for multi-account setup
- Dedicated logging/security account. Ship CloudTrail, Config, and GuardDuty findings there
- SCPs: deny root usage, deny disabling CloudTrail/GuardDuty, enforce region restrictions

## IAM
- Least privilege. No wildcard actions/resources (`*`) in production
- No long-lived human access keys. Use IAM Identity Center, roles, temp credentials
- EC2/Lambda/ECS: instance profiles and execution roles. Never credentials in code or env vars
- EKS: IRSA (IAM Roles for Service Accounts) per pod. No node-level roles for app permissions
- Separate roles per service and environment. No shared roles across workloads
- Permission boundaries for delegated admin. Prevents privilege escalation via role creation
- MFA on all IAM users. Root locked — never used
- Rotate credentials. Audit via IAM Access Analyzer. Remove unused permissions

## Secrets
- Store in Secrets Manager or SSM Parameter Store (SecureString). Never in env vars, AMIs, images, Terraform state, or CloudFormation parameters (use SSM/Secrets Manager references)
- Auto-rotate via Secrets Manager rotation lambdas
- Reference by ARN in task definitions and Lambda config. Never pass values directly

## Networking
- VPC per environment. Public subnets: load balancers only. Private: compute and data
- Security groups: ingress from known sources only. No `0.0.0.0/0` except ALB port 443
- WAF in front of ALB and CloudFront for all public-facing workloads
- No EC2 public IPs unless required. Session Manager for all access — no SSH
- NACLs as secondary subnet-level layer
- VPC Flow Logs enabled. Ship to CloudWatch or S3
- PrivateLink for AWS service access where internet routing is avoidable

## Security
- CloudTrail in all regions. Logs to dedicated locked-down S3 bucket
- GuardDuty enabled. Security Hub enabled with baseline standard (AWS Foundational or CIS)
- Macie enabled on S3 buckets containing sensitive or PII data
- S3: block public access at account level. Explicit bucket policies only
- S3 versioning + MFA delete on sensitive buckets
- S3 lifecycle policies: transition to IA/Glacier, expire old versions. Unbounded storage compounds cost
- KMS: customer-managed keys (CMK) for sensitive data at rest. Audit key usage
- Config enabled with conformance packs for drift detection
- ECR: image scanning on push. Block deploy on critical/high CVEs

## Compute
- Lambda: least-privilege role, explicit timeout and memory, concurrency limits, dead-letter queues
- ECS: Fargate preferred. Task definitions: read-only root filesystem, no `privileged`, drop unused Linux capabilities
- EKS: Fargate or managed node groups. Pod security standards enforced. IRSA per workload
- Unmanaged EC2 nodes require justification
- Patch AMIs regularly via EC2 Image Builder. No unpatched instances
- Auto Scaling groups for all stateless compute. No single-instance production

## IaC
- All infrastructure as code (CDK, Terraform, CloudFormation). No manual console changes in production
- IaC in version control. Changes via PR, not direct apply
- Drift detection enabled in CloudFormation. Config rules catch out-of-band changes
- Stack/workspace separation per environment. No shared state across envs
- Secrets never in IaC source. Use SSM/Secrets Manager references at deploy time

## Ops
- Tag all resources: `env`, `team`, `service`, `owner`
- CloudWatch Logs retention set explicitly on all log groups. Default is indefinite — costs accumulate
- CloudWatch alarms on error rates, latency, queue depth
- X-Ray or ADOT (AWS Distro for OpenTelemetry) for distributed tracing
- Savings plans or reserved instances for predictable baseline
- Billing alarms and budgets set. Unexpected spikes require investigation
- Multi-AZ for all stateful services (RDS, ElastiCache). Single-AZ not production
- RDS: automated backups on, deletion protection on, encryption at rest on


---

<!-- agentguard:skill:docker -->

# Docker

## Image security
- Never run as root. Prefer images with built-in non-root user: distroless `nonroot`, `node` user in Node images, `nobody` in Alpine. Otherwise add non-root user and switch: `USER appuser`
- Minimal base: `distroless`, `alpine`, or official slim variants
- Pin by digest or immutable tag. Never `FROM node:latest` or `image: myapp:latest` in Compose
- Multi-stage builds: build in full image, copy only artifact to minimal runtime image
- No build tools in final image
- Scan with Trivy or Grype in CI. Fail on critical/high CVEs
- Multi-arch: build with `--platform linux/amd64,linux/arm64` for cross-platform targets

## Dockerfile
- One process per container
- Enable BuildKit: `DOCKER_BUILDKIT=1`. Use `--mount=type=cache` for dependency caches, `--mount=type=secret` for build-time secrets
- `COPY` specific files. Avoid `COPY . .` when targeted copy suffices
- Layer order: least → most frequently changed. `COPY package.json` before `COPY src/`
- `.dockerignore`: exclude `.git`, `node_modules`, test files, secrets, `.env`
- Explicit `WORKDIR`. No implicit root working dir
- `ENTRYPOINT` for executable, `CMD` for default args
- No secrets in `ENV`, `ARG`, or `RUN` — persist in layer history. Use `--mount=type=secret`
- `HEALTHCHECK` on all long-running services

## Runtime
- Read-only root filesystem where possible: `--read-only`
- Drop all capabilities, re-add only what's needed: `--cap-drop ALL --cap-add NET_BIND_SERVICE`
- No `--privileged` in production
- Set resource limits: `--memory`, `--cpus`
- Named volumes for persistent data. No bind mounts in production
- No secrets via env vars. Use Docker secrets or mounted secret files
- Log rotation: set `--log-opt max-size=10m --log-opt max-file=3`. Unbounded logs fill disks

## Compose
- `compose.yml` for local dev only. Production: Kubernetes, ECS, or equivalent
- Explicit dependencies: `depends_on` + `condition: service_healthy`
- Named volumes for persistent data. Never rely on container filesystem
- `env_file` for local config. Never commit `.env` with real secrets
- `restart: unless-stopped` for crash-resilient services
- Custom networks per service group. Avoid default bridge
- `profiles:` for optional services (e.g. debug tools, mock servers). Keep default startup lean

## Maintenance
- `docker system prune -f` regularly. Dangling images and stopped containers accumulate fast
- `docker image prune -a` to remove unused images. Run in CI after builds
- Inspect layer bloat with `dive` before pushing large images

## Local tooling
- **Colima**: `colima start --cpu 4 --memory 8 --disk 60`. Default VM is undersized
- Switch context after start: `docker context use colima`
- `colima stop` when not in use. Idle VM still consumes resources
- **OrbStack**: preferred on Apple Silicon — lower memory overhead, faster mounts
- Both are license-free alternatives to Docker Desktop for teams
- Lima/Colima: use `~/.lima/<profile>` for multiple VM profiles (e.g. `arm64`, `rosetta`)


---

<!-- agentguard:skill:go -->

# Go

## Project structure
- `go.mod` at repo root. Module path matches repo URL: `module github.com/org/repo`
- Pin Go version in `go.mod`: `go 1.25`. Toolchain auto-selects via `toolchain` directive
- Tool dependencies via `go.mod` `tool` directives (1.24+). `go get -tool golang.org/x/tools/cmd/stringer`
- Standard layout: `cmd/` for binaries, `internal/` for private packages, `pkg/` only if genuinely public
- No circular imports. `internal/` enforces package boundaries
- `go.sum` committed. Never manually edited

## Errors
- Errors are values. Return `error` as last return value
- Wrap with context: `fmt.Errorf("op failed: %w", err)`. Always `%w`, not `%v`, when caller may inspect
- Sentinel errors: `var ErrNotFound = errors.New("not found")`. Use `errors.Is` to check, not `==`
- Custom error types: implement `Error() string`. Use `errors.As` to extract
- Never ignore errors. `_ = f()` only with explicit justification in comment
- No `panic` in library code. Reserve for truly unrecoverable states in `main`
- Check errors immediately after call. No deferred error checks buried in logic

## Interfaces
- Define interfaces at point of use (consumer), not point of implementation
- Small interfaces. Prefer single-method interfaces: `io.Reader`, `io.Writer`
- Accept interfaces, return concrete types
- No interface for a single implementation unless testing or future extensibility is clear
- `interface{}` → `any` (Go 1.18+). Use `any` everywhere
- Embed interfaces to compose: `type ReadWriter interface { Reader; Writer }`

## Generics
- Use generics to eliminate identical logic across types. Not for premature abstraction
- Constrain tightly: `[T int | int64]` over `[T any]` when type matters
- `comparable` constraint for map keys and equality checks
- `golang.org/x/exp/slices` and `maps` patterns now in stdlib (`slices`, `maps` packages, 1.21+)
- Range over func iterators (1.22+): use `iter.Seq` and `iter.Seq2` for custom iterables
- Generic type aliases fully supported (1.24+): `type Set[T comparable] = map[T]struct{}`

## Concurrency
- Share memory by communicating. Channels for ownership transfer, `sync` for shared state
- Always specify goroutine lifecycle: who starts it, who stops it, how caller knows it's done
- `context.Context` as first arg to every blocking or long-running function. Respect cancellation
- `select` with `ctx.Done()` in every goroutine that blocks on channel or I/O
- `sync.WaitGroup` to wait for goroutine group. `errgroup.Group` when any error should cancel all
- `sync.Mutex` over channels for protecting shared state. Embed mutex with the data it protects
- Race detector always on in tests and CI: `go test -race ./...`
- No goroutine leaks. Profile with `goleak` in tests for long-running services
- Buffered channels: document capacity rationale. Default to unbuffered
- GOMAXPROCS defaults to cgroup CPU limit on Linux (1.25+) — container deployments no longer need manual tuning

## Context
- `context.Background()` at program entry only (`main`, top-level server handler, test root)
- Never store context in struct. Pass explicitly
- Cancel functions always deferred: `ctx, cancel := context.WithTimeout(...); defer cancel()`
- Propagate deadlines from inbound requests to all outbound calls (HTTP, DB, gRPC)
- `context.WithValue` only for request-scoped metadata (trace ID, auth token). Not for optional function params. Key type must be unexported to avoid collisions

## HTTP and networking
- `net/http`: always set `ReadTimeout`, `WriteTimeout`, `IdleTimeout` on `http.Server`. No default server
- Close response bodies: `defer resp.Body.Close()` immediately after nil error check
- Use `http.NewRequestWithContext` — never `http.NewRequest` in production code
- Validate and sanitize all inbound data. Use `net/url` for URL construction, not string concat
- TLS: `tls.Config` with `MinVersion: tls.VersionTLS12`. Prefer TLS 1.3

## Security
- Never construct SQL with string concat. Use parameterized queries or an ORM that does
- `crypto/rand` for all random tokens, IDs, secrets. Never `math/rand`
- Hash passwords with `bcrypt` or `argon2`. Never `sha256` or `md5` for passwords
- Avoid `html/template` bypass (`template.HTML`, `template.JS`). Auto-escaping is the point
- `os/exec`: never pass user input directly to shell. Use arg list form, not string form
- `filepath.Clean` and `filepath.Join` for all path construction. Validate result stays within allowed root
- `govulncheck ./...` in CI. Scans modules and call graph for known CVEs
- Secrets from env or secret manager at startup. Never hardcoded or in config files committed to git

## Testing
- Table-driven tests as default pattern. `t.Run` per case
- `t.Parallel()` in all unit tests that don't share mutable state
- `testify/assert` or stdlib `cmp` for assertions. Avoid rolling custom diff logic
- Use `t.TempDir()` for temp files — auto-cleaned. Never `os.TempDir()` directly in tests
- Fuzz tests (`func FuzzX(f *testing.F)`) for parsers, decoders, untrusted input handlers
- Benchmarks (`func BenchmarkX(b *testing.B)`) for hot paths. Run with `-benchmem`
- `httptest.NewRecorder` and `httptest.NewServer` for HTTP handler tests. No real network in unit tests
- Coverage: `go test -cover ./...`. Track but don't cargo-cult 100%
- Integration and unit tests separated via build tags: `//go:build integration`

## Tooling
- Format: `gofmt` or `goimports` on save. No style debates
- Lint: `golangci-lint` with at minimum `errcheck`, `govet`, `staticcheck`, `gosec` enabled
- `go vet ./...` in CI. Catches real bugs, not style
- `govulncheck ./...` in CI for supply chain security
- `go mod tidy` before every commit. Keeps `go.sum` clean
- `go build -trimpath` for reproducible builds. Removes local paths from binaries
- Multi-platform: `GOOS=linux GOARCH=amd64 go build`. Test on target arch in CI
- `go tool pprof` for CPU/memory profiling. `net/http/pprof` endpoint in long-running services (behind auth)

## Performance
- Preallocate slices and maps when length known: `make([]T, 0, n)`, `make(map[K]V, n)`
- Avoid allocations in hot paths. Benchmark before optimizing. `go test -benchmem`
- `sync.Pool` for frequently allocated short-lived objects (e.g. buffers)
- String builder: `strings.Builder` for loops. Never `+=` string concat in loops
- `io.Reader`/`io.Writer` chains over loading full content into memory
- Profile first. `pprof` before any micro-optimization
