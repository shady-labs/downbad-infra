#!/bin/sh
# Served by /install.sh with the build inputs embedded. Run the dashboard command.
# Verify the host helper independently of the running container. The private
# scratch directory and the release key come from this signed installer.
setup_host_updates() (
  unset OVERLINE_CODE OVERLINE_TOKEN OVERLINE_CHECKS token
  tag='v1.6.0'
  case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) exit 1 ;;
  esac
  binary="downbad-agent-linux-$arch"
  cd "$scratch" || exit 1
  for asset in SHA256SUMS SHA256SUMS.sig "$binary"; do
    curl -qfsSL --proto '=https' --proto-redir '=https' --max-time 90 --max-filesize 67108864 \
      "https://github.com/shady-labs/downbad-agent/releases/download/$tag/$asset" -o "$asset" || exit 1
  done
  cat >public.pem <<'DOWNBAD_PUBLIC'
-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEANGtk7y4nPrziWr48Qk5ur/PPiY+gLv2p1xixeSMsLLs=
-----END PUBLIC KEY-----
DOWNBAD_PUBLIC
  base64 -d <SHA256SUMS.sig >signature || exit 1
  printf 'downbad-agent\n%s\n' "$tag" >message || exit 1
  cat SHA256SUMS >>message || exit 1
  openssl pkeyutl -verify -pubin -inkey public.pem -rawin -in message -sigfile signature >/dev/null || exit 1
  expected=$(awk -v file="$binary" '$2==file {print $1}' SHA256SUMS) || exit 1
  [ "$expected" = "$(sha256sum "$binary" | cut -d ' ' -f1)" ] && [ "${#expected}" = 64 ] || exit 1
  chmod 700 "$binary" || exit 1
  "./$binary" updates setup
)

install_overline() {
  set -eu
  umask 077
  : "${OVERLINE_URL:?Copy the command from Infrastructure}" "${OVERLINE_CODE:?Missing install code}"
  case "$OVERLINE_URL" in
    https://*|http://localhost:*|http://127.0.0.1:*|http://\[::1\]:*) ;;
    *) echo 'Open pninefive over HTTPS to install the agent.' >&2; exit 1 ;;
  esac
  [ "$(uname -s)" = Linux ] || { echo 'Run this on your Linux server.' >&2; exit 1; }
  docker info >/dev/null || { echo 'Check Docker access and try again.' >&2; exit 1; }
  if docker container inspect overline-agent >/dev/null 2>&1; then
    echo 'An overline-agent container already exists. Check docker logs overline-agent.' >&2
    exit 1
  fi

  scratch=$(mktemp -d)
  trap 'rm -rf "$scratch"' EXIT
  build="$scratch/build"
  mkdir "$build"
  disk="$HOME/.overline-disk"
  mkdir -p "$disk"
  if [ -L "$disk" ] || [ -n "$(ls -A "$disk")" ]; then
    echo "$disk must be an empty directory." >&2
    exit 1
  fi
  config="$HOME/.overline/services"
  mkdir -p "$config"
  chmod 755 "$config"
  if [ -e "$config/interfaces" ] || [ -L "$config/interfaces" ]; then
    echo 'Review and move ~/.overline/services/interfaces before installing. Restore it only for the intended workspace.' >&2
    exit 1
  fi
  if [ -z "${OVERLINE_CHECKS:-}" ] && [ -s "$config/checks" ]; then
    echo 'Existing private checks found. Review and move ~/.overline/services/checks before installing.' >&2
    exit 1
  fi
  if [ "${OVERLINE_DOCKER:-0}" != 1 ] && [ -f "$config/docker" ]; then
    echo 'Existing Docker snapshot found. Remove the overline-docker cron job and snapshot or enable Docker monitoring.' >&2
    exit 1
  fi
  if [ -n "${OVERLINE_CHECKS:-}" ]; then
    printf '%s' "$OVERLINE_CHECKS" | base64 -d > "$scratch/checks"
    if [ -e "$config/checks" ] && ! cmp -s "$config/checks" "$scratch/checks"; then
      echo 'Existing checks differ. Back up ~/.overline/services/checks before replacing it.' >&2
      exit 1
    fi
    install -m 644 "$scratch/checks" "$config/checks"
  fi
  if [ "${OVERLINE_DOCKER:-0}" = 1 ]; then
    command -v crontab >/dev/null || { echo 'Install and enable cron for Docker monitoring.' >&2; exit 1; }
    cat > "$HOME/.overline/snapshot" <<'SNAPSHOT'
#!/bin/sh
set -eu
cd "$HOME/.overline/services"
tmp=$(mktemp ./snapshot.XXXXXX)
diagnostic=$(mktemp ./error.XXXXXX)
trap 'rm -f "$tmp" "$diagnostic"' EXIT
if ! docker ps -a --format '{{.Names}}\t{{.State}}\t{{.Status}}' > "$tmp" 2>"$diagnostic"; then
  issue=unavailable
  if grep -qi 'permission denied' "$diagnostic"; then issue=permission; fi
  printf '%s\n' "$issue" > "$tmp"
  chmod 644 "$tmp"
  mv "$tmp" docker.issue
  exit 1
fi
chmod 644 "$tmp"
mv "$tmp" docker
rm -f docker.issue
SNAPSHOT
    sh "$HOME/.overline/snapshot"
  fi
  cat > "$build/Dockerfile" <<'OVERLINE_EOF'
FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY go.mod main.go report.go services.go ./
RUN CGO_ENABLED=0 go build -trimpath -o /agent .

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /agent /overline-agent
USER 65534:65534
ENTRYPOINT ["/overline-agent"]

OVERLINE_EOF
cat > "$build/go.mod" <<'OVERLINE_EOF'
module overline/agent

go 1.27.5

require (
	github.com/shirou/gopsutil/v4 v4.26.11
	golang.org/x/sys v0.50.0
)

require (
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/go-ole/go-ole v1.2.6 // indirect
	github.com/lufia/plan9stats v0.0.0-20211012122336-39d0f177ccd0 // indirect
	github.com/power-devops/perfstat v0.0.0-20260916203055-22a1a467d9f0 // indirect
	github.com/tklauser/go-sysconf v0.4.0 // indirect
	github.com/tklauser/numcpus v0.12.0 // indirect
	github.com/yusufpapurcu/wmi v1.2.4 // indirect
)

OVERLINE_EOF
cat > "$build/report.go" <<'OVERLINE_EOF'
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Host builds initialize from VERSION. The slim Docker build injects it at build time.
var agentVersion = "v1.6.0"
var lifecycleCommand func([]string) error

func platformKind() string {
	switch runtime.GOOS {
	case "windows":
		return "windows"
	case "darwin":
		return "macos"
	default:
		if _, err := os.Stat("/.dockerenv"); err == nil || os.Getenv("OVERLINE_DISK_PATH") == "/disk" {
			return "docker"
		}
		return "linux"
	}
}

const reportPeriod = 30 * time.Second

// Never forward the credential to a redirect target or retry within a sample.
func reportingClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

type sample struct {
	Interfaces []interfaceReport `json:"interfaces,omitempty"`
	OS         string            `json:"os"`
	Services   services          `json:"services"`
	CPU        int               `json:"cpu"`
	Memory     uint64            `json:"memory"`
	MemoryUsed uint64            `json:"memoryUsed"`
	Disk       uint64            `json:"disk"`
	DiskUsed   uint64            `json:"diskUsed"`
	RX         uint64            `json:"rx"`
	TX         uint64            `json:"tx"`
	Uptime     uint64            `json:"uptime"`
	Cores      int               `json:"cores"`
	Kernel     string            `json:"kernel"`
	Arch       string            `json:"arch"`
}

func rate(before, after uint64, seconds float64) uint64 {
	if after < before || seconds <= 0 {
		return 0
	}
	return uint64(float64(after-before) / seconds)
}

var errLegacy = errors.New("receiver does not support observation quality, next report will use legacy fields")

// One attempt per sample. Limit fallback to the old receiver's explicit schema
// rejection. Re-probe after ten minutes so an API upgrade restores coverage.
type sender struct {
	legacyUntil time.Time
	interfaces  bool
}

func (r *sender) send(ctx context.Context, client *http.Client, endpoint, token string, s sample) error {
	if time.Now().Before(r.legacyUntil) {
		s.Services.ObservationQuality = nil
	}
	if !r.interfaces || s.Services.ObservationQuality == nil {
		s.Interfaces = nil
	}
	r.interfaces = false
	err := r.report(ctx, client, endpoint, token, s)
	if errors.Is(err, errLegacy) {
		if len(s.Interfaces) > 0 {
			// The receiver rolled back. Preserve observation quality while
			// dropping the new field on the next scheduled sample.
			return errInterfacesUnsupported
		}
		r.legacyUntil = time.Now().Add(10 * time.Minute)
	}
	return err
}

func (r *sender) report(ctx context.Context, client *http.Client, endpoint, token string, s sample) error {
	body, err := json.Marshal(s)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	if agentVersion != "dev" {
		meta, _ := json.Marshal(struct {
			Version string `json:"version"`
			Kind    string `json:"kind"`
		}{agentVersion, platformKind()})
		req.Header.Set("Downbad-Agent", string(meta))
	}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Transport errors can quote data returned by the remote endpoint.
		return errConnection
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusBadRequest && s.Services.ObservationQuality != nil {
		var rejection struct{ Error string }
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&rejection) == nil && rejection.Error == "Unsupported report field." {
			return errLegacy
		}
	} else {
		io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	}
	if res.StatusCode != 204 {
		return reportRejection(res.StatusCode)
	}
	r.interfaces = res.Header.Get("Pninefive-Interfaces") == "1"
	return nil
}

var errInterfacesUnsupported = errors.New("receiver no longer supports interface reports")
var errConnection = errors.New("report request failed. Check the connection to the dashboard")

type reportRejection int

func (r reportRejection) Error() string { return fmt.Sprintf("report rejected: HTTP %d", int(r)) }

// The Linux installer exports only main, report and services. Keep the shared
// collector here so the offline build also uses the exact same wire format.
const maxBps = 1_000_000_000_000_000

type interfaceReport struct {
	Slot     int     `json:"slot"`
	State    string  `json:"state"`
	RX       *uint64 `json:"rxBps,omitempty"`
	TX       *uint64 `json:"txBps,omitempty"`
	Capacity uint64  `json:"capacityBps,omitempty"`
}

// Identity is only compared in memory. A new device with the old name
// must never inherit counters from its predecessor.
type localInterface struct {
	slot     int
	name     string
	capacity uint64
	index    int
	hardware string
	rx, tx   uint64
	seen     bool
}

type networkSnapshot struct {
	selected []localInterface
	invalid  bool
}

var interfaceLine = regexp.MustCompile(`^([1-8])[ \t]+(-|[1-9][0-9]{0,15}[KMGT]?bps)[ \t]+([^\x00-\x1f\x7f]+)$`)

func parseInterfaces(data string) networkSnapshot {
	var result networkSnapshot
	invalid := networkSnapshot{invalid: true}
	if len(data) > 4096 || !utf8.ValidString(data) {
		return invalid
	}
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := interfaceLine.FindStringSubmatch(line)
		if m == nil || len(m[3]) > 256 {
			return invalid
		}
		n := localInterface{slot: int(m[1][0] - '0'), name: m[3]}
		if m[2] != "-" {
			raw := strings.TrimSuffix(m[2], "bps")
			unit := uint64(1)
			if power := strings.IndexByte("KMGT", raw[len(raw)-1]); power >= 0 {
				for i := 0; i <= power; i++ {
					unit *= 1000
				}
				raw = raw[:len(raw)-1]
			}
			count, err := strconv.ParseUint(raw, 10, 64)
			if err != nil || count > maxBps/unit {
				return invalid
			}
			n.capacity = count * unit
		}
		for _, prior := range result.selected {
			if prior.slot == n.slot || prior.name == n.name {
				return invalid
			}
		}
		result.selected = append(result.selected, n)
	}
	return result
}

func readInterfaces(dir string) networkSnapshot {
	path := filepath.Join(dir, "interfaces")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return networkSnapshot{}
	}
	invalid := networkSnapshot{invalid: true}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return invalid
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil {
		return invalid
	}
	result := parseInterfaces(string(data))
	if len(result.selected) == 0 {
		return result
	}
	all, err := net.Interfaces()
	for i := range result.selected {
		n := &result.selected[i]
		if err != nil {
			n.index = -1
			continue
		}
		for _, device := range all {
			if device.Name == n.name && device.Flags&net.FlagLoopback == 0 {
				n.index = device.Index
				n.hardware = string(device.HardwareAddr)
				break
			}
		}
	}
	return result
}

func (snapshot networkSnapshot) add(name string, rx, tx uint64) {
	for i := range snapshot.selected {
		n := &snapshot.selected[i]
		if n.name == name {
			n.rx, n.tx, n.seen = rx, tx, true
		}
	}
}

func (current networkSnapshot) delta(previous networkSnapshot, before, after time.Time) []interfaceReport {
	if len(current.selected) == 0 {
		return nil
	}
	// Compare wall and monotonic time because sleep can pause the latter.
	elapsed := after.Sub(before)
	wall := after.Round(0).Sub(before.Round(0))
	if wall <= 0 || wall > 2*reportPeriod {
		elapsed = 0
	}
	var baseline [9]localInterface
	for _, old := range previous.selected {
		baseline[old.slot] = old
	}
	reports := make([]interfaceReport, 0, len(current.selected))
	for _, n := range current.selected {
		reports = append(reports, n.measure(baseline[n.slot], elapsed))
	}
	return reports
}

func (n localInterface) measure(old localInterface, elapsed time.Duration) interfaceReport {
	r := interfaceReport{Slot: n.slot, Capacity: n.capacity}
	switch {
	case n.index == 0:
		r.State = "missing"
	case n.index < 0 || !n.seen:
		r.State = "unavailable"
	case !old.seen || old.index <= 0:
		r.State = "warming"
	case elapsed <= 0 || elapsed > 2*reportPeriod:
		r.State = "unavailable"
	case old.name != n.name || old.index != n.index || old.hardware != n.hardware || old.capacity != n.capacity || n.rx < old.rx || n.tx < old.tx:
		r.State = "reset"
	default:
		rx := float64(n.rx-old.rx) * 8 / elapsed.Seconds()
		tx := float64(n.tx-old.tx) * 8 / elapsed.Seconds()
		if rx > maxBps || tx > maxBps {
			r.State = "unavailable"
		} else {
			in, out := uint64(rx), uint64(tx)
			r.State, r.RX, r.TX = "ok", &in, &out
		}
	}
	return r
}

// Emit a bounded, local diagnostic on transitions and every five minutes
// during a fault. Neither configuration values nor remote errors are logged.
type diagnostics struct {
	lastSuccess, lastLog time.Time
	lastState            string
}

func collectorCode(code string) string {
	switch code {
	case "permission", "invalid", "stale", "limited", "unavailable", "off", "ok", "none", "warming", "reset", "missing":
		return code
	default:
		return "unknown"
	}
}

func (d *diagnostics) observe(now time.Time, s sample, invalidInterfaces bool, err error, emit func(bool, string)) {
	status := "ok"
	switch {
	case err == nil:
		d.lastSuccess = now
	case errors.Is(err, errConnection):
		status = "connection"
	case errors.Is(err, errLegacy), errors.Is(err, errInterfacesUnsupported):
		status = "schema"
	default:
		var rejected reportRejection
		if errors.As(err, &rejected) {
			status = fmt.Sprintf("http_%d", int(rejected))
		} else {
			status = "collection"
		}
	}
	docker, checks := "unknown", "unknown"
	if svc := s.Services; svc.ObservationQuality != nil {
		docker, checks = collectorCode(svc.Docker), collectorCode(svc.Config)
		if svc.DockerIssue != "none" {
			docker = collectorCode(svc.DockerIssue)
		}
		if svc.ChecksIssue != "none" {
			checks = collectorCode(svc.ChecksIssue)
		}
	}
	netState := "off"
	if invalidInterfaces {
		netState = "invalid"
	}
	for _, r := range s.Interfaces {
		// Any fault takes precedence over warming and healthy slots.
		if r.State == "ok" && netState == "warming" {
			continue
		}
		netState = collectorCode(r.State)
		if netState != "ok" && netState != "warming" {
			break
		}
	}
	warn := err != nil || (docker != "off" && docker != "ok") || checks != "ok" || (netState != "off" && netState != "ok" && netState != "warming")
	state := fmt.Sprintf("report=%s docker=%s checks=%s interfaces=%s", status, docker, checks, netState)
	if d.lastState == state && (!warn || now.Sub(d.lastLog) < 5*time.Minute) {
		return
	}
	d.lastLog, d.lastState = now, state
	last := "unknown"
	if !d.lastSuccess.IsZero() {
		last = d.lastSuccess.UTC().Format(time.RFC3339)
	}
	emit(warn, fmt.Sprintf("pninefive version=%s last_success=%s %s", agentVersion, last, state))
}

OVERLINE_EOF
cat > "$build/services.go" <<'OVERLINE_EOF'
package main

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type serviceCheck struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Up      bool   `json:"up"`
	Latency int64  `json:"latency"`
	Code    int    `json:"code,omitempty"`
	target  string
}
type containerStatus struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Health string `json:"health"`
}

// Absent on receivers predating observation quality. Unknown age is not zero.
type ObservationQuality struct {
	DockerAgeSeconds *int64 `json:"dockerAgeSeconds,omitempty"`
	DockerComplete   bool   `json:"dockerComplete"`
	DockerLimit      int    `json:"dockerLimit"`
	DockerIssue      string `json:"dockerIssue"`
	ChecksComplete   bool   `json:"checksComplete"`
	ChecksIssue      string `json:"checksIssue"`
}
type services struct {
	*ObservationQuality
	Checks     []serviceCheck    `json:"checks"`
	Containers []containerStatus `json:"containers"`
	Docker     string            `json:"docker"`
	Config     string            `json:"config"`
}

var containerName = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$")
var label = regexp.MustCompile("^[A-Za-z0-9_.-]{1,48}$")

// Targets only come from the local file. No DNS, proxy, credentials or redirects.
func parseCheck(line string) (serviceCheck, error) {
	fields := strings.Fields(line)
	invalid := errors.New("invalid local check")
	if len(fields) != 2 || !label.MatchString(fields[0]) || len(fields[1]) > 512 {
		return serviceCheck{}, invalid
	}
	u, err := url.Parse(fields[1])
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return serviceCheck{}, invalid
	}
	host := u.Hostname()
	if host == "localhost" {
		host = "127.0.0.1"
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || ip.Zone() != "" || !(ip.IsLoopback() || ip.IsPrivate()) {
		return serviceCheck{}, invalid
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "http" {
			port = "80"
		} else if u.Scheme == "https" {
			port = "443"
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return serviceCheck{}, invalid
	}
	u.Host = net.JoinHostPort(host, port)
	c := serviceCheck{Name: fields[0], Type: u.Scheme, target: u.String()}
	switch u.Scheme {
	case "tcp":
		if u.Path != "" {
			return serviceCheck{}, invalid
		}
		c.target = u.Host
	case "http", "https":
	default:
		return serviceCheck{}, invalid
	}
	return c, nil
}

func (c *serviceCheck) run(ctx context.Context) {
	start := time.Now()
	defer func() { c.Latency = time.Since(start).Milliseconds() }()
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if c.Type == "tcp" {
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", c.target)
		if err == nil {
			conn.Close()
			c.Up = true
		}
		return
	}
	req, err := http.NewRequestWithContext(ctx, "GET", c.target, nil)
	if err != nil {
		return
	}
	transport := http.Transport{DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 16384}
	res, err := transport.RoundTrip(req)
	if err == nil {
		res.Body.Close()
		c.Code = res.StatusCode
		c.Up = c.Code >= 200 && c.Code < 400
	}
}

func collectServices(dir string) services {
	return collectServicesContext(context.Background(), dir, true)
}

func collectServicesContext(ctx context.Context, dir string, dockerSnapshot bool) services {
	s := services{ObservationQuality: &ObservationQuality{DockerIssue: "none", DockerLimit: 50, ChecksIssue: "none"}, Checks: []serviceCheck{}, Containers: []containerStatus{}, Docker: "off", Config: "ok"}
	if f, err := os.Open(filepath.Join(dir, "checks")); err == nil {
		defer f.Close()
		seen := map[string]bool{}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			c, err := parseCheck(line)
			if err != nil || seen[c.Name] {
				s.ChecksIssue = "invalid"
				s.Config = "invalid"
				continue
			}
			if len(s.Checks) >= 8 {
				if s.ChecksIssue == "none" {
					s.ChecksIssue = "limited"
				}
				s.Config = "invalid"
				continue
			}
			seen[c.Name] = true
			s.Checks = append(s.Checks, c)
		}
		if scanner.Err() != nil {
			s.ChecksIssue = "invalid"
			s.Config = "invalid"
		}
	} else if !os.IsNotExist(err) {
		s.Config = "invalid"
		s.ChecksIssue = collectionIssue(err)
	}
	var wg sync.WaitGroup
	for i := range s.Checks {
		wg.Add(1)
		go func() { defer wg.Done(); s.Checks[i].run(ctx) }()
	}
	if dockerSnapshot {
		readDockerSnapshot(dir, &s)
		if reason, err := os.ReadFile(filepath.Join(dir, "docker.issue")); err == nil || !os.IsNotExist(err) {
			s.DockerComplete = false
			s.Docker = "invalid"
			s.DockerIssue = "unavailable"
			if string(reason) == "permission\n" {
				s.DockerIssue = "permission"
			}
		}
	}
	wg.Wait()
	if ctx.Err() != nil {
		s.Checks = []serviceCheck{}
		s.Config = "invalid"
		s.ChecksIssue = "unavailable"
	}
	s.ChecksComplete = s.Config == "ok"
	return s
}

func collectionIssue(err error) string {
	if os.IsPermission(err) {
		return "permission"
	}
	return "unavailable"
}

func readDockerSnapshot(dir string, s *services) {
	if f, err := os.Open(filepath.Join(dir, "docker")); err == nil {
		defer f.Close()
		s.Docker = "ok"
		info, err := f.Stat()
		if err != nil {
			s.Docker = "invalid"
			s.DockerIssue = collectionIssue(err)
			return
		}
		age := time.Since(info.ModTime())
		if age < 0 {
			s.Docker = "invalid"
			s.DockerIssue = "invalid"
			return
		}
		seconds := min(int64(age/time.Second), 315360000)
		s.DockerAgeSeconds = &seconds
		if age > 150*time.Second {
			s.Docker = "stale"
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			row := strings.Split(scanner.Text(), "\t")
			if len(row) != 3 || len(row[0]) > 128 || len(row[1]) > 24 || !containerName.MatchString(row[0]) || !label.MatchString(row[1]) {
				s.Docker = "invalid"
				continue
			}
			if len(s.Containers) >= s.DockerLimit {
				if s.Docker == "ok" {
					s.Docker = "limited"
				}
				break
			}
			health := "none"
			for _, name := range []string{"healthy", "unhealthy", "starting"} {
				if strings.Contains(row[2], "("+name+")") || strings.Contains(row[2], "(health: "+name+")") {
					health = name
				}
			}
			s.Containers = append(s.Containers, containerStatus{row[0], row[1], health})
		}
		if scanner.Err() != nil {
			s.Docker = "invalid"
		}
		s.DockerComplete = s.Docker == "ok"
		if !s.DockerComplete {
			s.DockerIssue = s.Docker
		}
	} else if !os.IsNotExist(err) {
		s.DockerIssue = collectionIssue(err)
		s.Docker = "invalid"
	}
}

OVERLINE_EOF
cat > "$build/main.go" <<'OVERLINE_EOF'
//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"

	"log"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type counters struct {
	network             networkSnapshot
	total, idle, rx, tx uint64
	at                  time.Time
}

func read(path string) (string, error) {
	data, err := os.ReadFile("/proc/" + path)
	return strings.TrimSpace(string(data)), err
}

func snapshot() (counters, error) {
	c := counters{at: time.Now(), network: readInterfaces("/overline")}
	stat, err := read("stat")
	if err != nil {
		return c, err
	}
	fields := strings.Fields(strings.SplitN(stat, "\n", 2)[0])
	if len(fields) < 9 || fields[0] != "cpu" {
		return c, errors.New("missing CPU counters")
	}
	// Guest counters are already included in user and nice.
	for i, raw := range fields[1:9] {
		ticks, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			return c, err
		}
		c.total += ticks
		if i == 3 || i == 4 {
			c.idle += ticks
		}
	}
	netdev, err := read("net/dev")
	if err != nil {
		return c, err
	}
	for _, line := range strings.Split(netdev, "\n") {
		name, values, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(name) == "lo" {
			continue
		}
		parts := strings.Fields(values)
		if len(parts) < 9 {
			return c, errors.New("missing network counters")
		}
		rx, err := strconv.ParseUint(parts[0], 10, 64)
		if err != nil {
			return c, err
		}
		tx, err := strconv.ParseUint(parts[8], 10, 64)
		if err != nil {
			return c, err
		}
		c.network.add(strings.TrimSpace(name), rx, tx)
		c.rx += rx
		c.tx += tx
	}
	return c, nil
}

func collect(prev, now counters, diskPath string) (sample, error) {
	s := sample{OS: runtime.GOOS, Cores: runtime.NumCPU(), Arch: runtime.GOARCH}
	if now.total <= prev.total || now.idle < prev.idle || now.idle-prev.idle > now.total-prev.total {
		return s, errors.New("CPU counters reset")
	}
	s.CPU = int(100*(1-float64(now.idle-prev.idle)/float64(now.total-prev.total)) + .5)
	elapsed := now.at.Sub(prev.at).Seconds()
	s.Interfaces = now.network.delta(prev.network, prev.at, now.at)
	s.RX = rate(prev.rx, now.rx, elapsed)
	s.TX = rate(prev.tx, now.tx, elapsed)
	mem, err := read("meminfo")
	if err != nil {
		return s, err
	}
	var available uint64
	var found bool
	for _, line := range strings.Split(mem, "\n") {
		if strings.HasPrefix(line, "MemTotal:") {
			fmt.Sscanf(line, "MemTotal: %d", &s.Memory)
		}
		if strings.HasPrefix(line, "MemAvailable:") {
			_, err := fmt.Sscanf(line, "MemAvailable: %d", &available)
			found = err == nil
		}
	}
	if !found || s.Memory == 0 || available > s.Memory {
		return s, errors.New("missing memory counters")
	}
	s.MemoryUsed = (s.Memory - available) * 1024
	s.Memory *= 1024
	var fs syscall.Statfs_t
	if err := syscall.Statfs(diskPath, &fs); err != nil {
		return s, err
	}
	s.Disk = fs.Blocks * uint64(fs.Bsize)
	s.DiskUsed = (fs.Blocks - fs.Bfree) * uint64(fs.Bsize)
	uptime, err := read("uptime")
	if err != nil {
		return s, err
	}
	var seconds float64
	if _, err := fmt.Sscan(uptime, &seconds); err != nil {
		return s, err
	}
	s.Uptime = uint64(seconds)
	s.Kernel, err = read("sys/kernel/osrelease")
	return s, err
}

// Only the host build registers enrollment. The container remains a standalone reporter.
var enrollCommand func() error

func main() {
	if len(os.Args) > 1 && os.Args[1] == "updates" && lifecycleCommand != nil {
		if err := lifecycleCommand(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 1 {
		if len(os.Args) != 2 || os.Args[1] != "enroll" || enrollCommand == nil {
			log.Fatal("Usage: downbad-agent enroll")
		}
		if err := enrollCommand(); err != nil {
			log.Fatal(err)
		}
		return
	}
	origin, err := url.Parse(os.Getenv("OVERLINE_URL"))
	if err != nil || origin.Hostname() == "" || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" || (origin.Path != "" && origin.Path != "/") {
		log.Fatal("Set OVERLINE_URL to the pninefive HTTPS origin")
	}
	host := origin.Hostname()
	local := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if origin.Scheme != "https" && !(local && origin.Scheme == "http") {
		log.Fatal("HTTPS is required outside loopback")
	}
	token := os.Getenv("OVERLINE_TOKEN")
	if len(token) != 47 || !strings.HasPrefix(token, "ova_") {
		log.Fatal("Set OVERLINE_TOKEN to the server reporting token")
	}
	disk := os.Getenv("OVERLINE_DISK_PATH")
	if disk == "" {
		disk = "/"
	}
	client := reportingClient(10 * time.Second)
	previous, err := snapshot()
	if err != nil {
		log.Fatal("Host counters unavailable. Check permissions.")
	}
	time.Sleep(time.Second)
	ticker := time.NewTicker(reportPeriod)
	defer ticker.Stop()
	var reporter sender
	var diag diagnostics
	for {
		var metrics sample
		current, err := snapshot()
		if err == nil {
			metrics, err = collect(previous, current, disk)
			previous = current
			if err == nil {
				metrics.Services = collectServices("/overline")
				err = reporter.send(context.Background(), client, origin.JoinPath("v1/agent/report").String(), token, metrics)
			}
		}
		diag.observe(time.Now(), metrics, current.network.invalid, err, func(_ bool, line string) { log.Print(line) })
		<-ticker.C
	}
}

OVERLINE_EOF
  echo 'Building the pninefive agent…'
  image=$(docker build -q -t overline-agent:local "$build")
  token=$(printf 'Authorization: Bearer %s\n' "$OVERLINE_CODE" |
    curl -qfsS --max-time 30 -X POST -H @- "$OVERLINE_URL/v1/agent/claim") || {
      echo 'Claim not confirmed. Check Infrastructure and the local service. Only recover an expired unclaimed server after confirming its identity.' >&2
      exit 1
    }
  unset OVERLINE_CODE
  case "$token" in ova_*) ;; *) echo 'Invalid enrollment response.' >&2; exit 1 ;; esac
  [ "${#token}" -eq 47 ] || exit 1
  OVERLINE_TOKEN="$token" docker run -d --name overline-agent --restart unless-stopped \
    --network host --read-only --cap-drop ALL --env OVERLINE_URL --env OVERLINE_TOKEN \
    --mount "type=bind,src=$config,dst=/overline,readonly" \
    -e OVERLINE_DISK_PATH=/disk --mount "type=bind,src=$disk,dst=/disk,readonly" "$image" || {
      echo 'Claim succeeded but Docker did not start. Check the existing container and Infrastructure. Do not enroll again.' >&2
      exit 1
    }
  if [ "${OVERLINE_DOCKER:-0}" = 1 ]; then
    if ! LC_ALL=C crontab -l > "$scratch/cron" 2>"$scratch/error"; then
      grep -qi 'no crontab' "$scratch/error" || { cat "$scratch/error" >&2; exit 1; }
    fi
    if ! grep -q '# overline-docker$' "$scratch/cron"; then
      echo '* * * * * sh "$HOME/.overline/snapshot" # overline-docker' >> "$scratch/cron"
      crontab "$scratch/cron"
    fi
  fi
  if [ "${DOWNBAD_AUTO_UPDATE:-1}" != 0 ]; then
    if setup_host_updates; then
      echo 'Stable updates scheduled. Manage automatic updates in Infrastructure.'
    else
      echo 'Monitoring is installed. Use Enable updates in Infrastructure to finish scheduling updates.' >&2
    fi
  fi
  echo 'Agent started. Check Infrastructure for the first report or run docker logs overline-agent.'
}
install_overline
