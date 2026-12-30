package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/oberwager/profile-stats/internal/cache"
	"github.com/oberwager/profile-stats/internal/sources"
)

const (
	ttlStats      = 60 * time.Minute
	ttlCluster    = 30 * time.Minute
	ttlPipeline   = 5 * time.Minute
	ttlServices   = 1 * time.Minute
	ttlLetterboxd = 30 * time.Minute
)

// Config holds all server configuration.
type Config struct {
	Port               string
	AllowedOrigin      string
	PrometheusURL      string
	AlertmanagerURL    string
	UptimeKumaURL      string
	UptimeKumaKey      string
	GitHubPAT          string
	GitHubOwner        string
	ManagedRepos       []string
	LetterboxdUsername string
}

// Server holds all clients, cache, config, and state.
type Server struct {
	cache         *cache.Cache
	prometheus    *sources.PrometheusClient
	alertmanager  *sources.AlertmanagerClient
	uptimeKuma    *sources.UptimeKumaClient
	github        *sources.GitHubClient
	letterboxd    *sources.LetterboxdClient
	managedRepos  []string
	owner         string
	allowedOrigin string
	version       string
	startedAt     time.Time
	upstreamMu    sync.Mutex
	upstreams     UpstreamHealth
}

func NewServer(cfg Config, version string) *Server {
	return &Server{
		cache:         cache.New(),
		prometheus:    sources.NewPrometheusClient(cfg.PrometheusURL),
		alertmanager:  sources.NewAlertmanagerClient(cfg.AlertmanagerURL),
		uptimeKuma:    sources.NewUptimeKumaClient(cfg.UptimeKumaURL, cfg.UptimeKumaKey),
		github:        sources.NewGitHubClient(cfg.GitHubPAT, cfg.GitHubOwner),
		letterboxd:    sources.NewLetterboxdClient(cfg.LetterboxdUsername),
		managedRepos:  cfg.ManagedRepos,
		owner:         cfg.GitHubOwner,
		allowedOrigin: cfg.AllowedOrigin,
		version:       version,
		startedAt:     time.Now(),
	}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /v1/stats", s.handleStats)
	mux.HandleFunc("GET /v1/cluster", s.handleCluster)
	mux.HandleFunc("GET /v1/pipeline", s.handlePipeline)
	mux.HandleFunc("GET /v1/services", s.handleServices)
	mux.HandleFunc("GET /v1/letterboxd", s.handleLetterboxd)
	return CORSMiddleware(s.allowedOrigin)(RateLimitMiddleware(mux))
}

func writeJSON(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(data)
}

// writeCachedJSON serves cached bytes with an ETag and a max-age that ends
// when the server-side entry expires.
func writeCachedJSON(w http.ResponseWriter, r *http.Request, data []byte, expires time.Time) {
	sum := sha256.Sum256(data)
	etag := `W/"` + hex.EncodeToString(sum[:8]) + `"`
	maxAge := max(int(time.Until(expires).Seconds()), 0)

	h := w.Header()
	h.Set("ETag", etag)
	h.Set("Cache-Control", "public, max-age="+strconv.Itoa(maxAge))

	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, data)
}

// etagMatches reports whether an If-None-Match header matches etag, using
// the weak comparison RFC 9110 requires for If-None-Match.
func etagMatches(ifNoneMatch, etag string) bool {
	if ifNoneMatch == "" {
		return false
	}
	want := strings.TrimPrefix(etag, "W/")
	for tag := range strings.SplitSeq(ifNoneMatch, ",") {
		tag = strings.TrimSpace(tag)
		if tag == "*" || strings.TrimPrefix(tag, "W/") == want {
			return true
		}
	}
	return false
}

// roundTo rounds x to the given number of decimal places. Floats in responses
// are rounded to the precision lucas.tools displays them at: extra digits are
// bytes on the wire that never reach the screen.
func roundTo(x float64, places int) float64 {
	p := math.Pow10(places)
	return math.Round(x*p) / p
}

func formatUptime(seconds int64) string {
	days := seconds / 86400
	hours := (seconds % 86400) / 3600
	if days > 0 {
		return fmt.Sprintf("%d days %d hours", days, hours)
	}
	return fmt.Sprintf("%d hours", hours)
}

func formatBytes(b int64) string {
	const mb = 1024 * 1024
	const kb = 1024
	if b >= mb {
		return fmt.Sprintf("%.1f MB", float64(b)/float64(mb))
	}
	if b >= kb {
		return fmt.Sprintf("%d KB", b/kb)
	}
	return fmt.Sprintf("%d B", b)
}

// runDurationStart returns the timestamp a workflow run's execution actually
// began from. run_started_at resets whenever a run is re-run, unlike
// created_at, which stays pinned to the original trigger time; using
// created_at here would make "re-run jobs" on an old run balloon the
// measured duration to the age of the original run.
func runDurationStart(run sources.WorkflowRun) time.Time {
	if !run.RunStartedAt.IsZero() {
		return run.RunStartedAt
	}
	return run.CreatedAt
}

func formatDuration(seconds int) string {
	if seconds >= 60 {
		return fmt.Sprintf("%dm %ds", seconds/60, seconds%60)
	}
	return fmt.Sprintf("%ds", seconds)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.upstreamMu.Lock()
	ups := s.upstreams
	s.upstreamMu.Unlock()

	hr := HealthResponse{
		Status:    "ok",
		Version:   s.version,
		StartedAt: s.startedAt,
		Upstreams: ups,
	}

	data, err := json.Marshal(hr)
	if err != nil {
		slog.Warn("health marshal error", "error", err)
		data = []byte(`{"status":"ok"}`)
	}
	writeJSON(w, data)
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if data, expires, ok := s.cache.Get("stats"); ok {
		w.Header().Set("Server-Timing", "stats;desc=\"cached\";dur=0")
		writeCachedJSON(w, r, data, expires)
		return
	}

	ctx := r.Context()

	var (
		clusterData      []byte
		pipelineData     []byte
		servicesData     []byte
		letterboxdData   []byte
		repoURL          string
		lastPushRepoName string
		lastPushedAt     time.Time
	)

	var clusterDur, servicesDur, lastPushDur, letterboxdDur time.Duration
	var pt pipelineTiming

	eg, ctx2 := errgroup.WithContext(ctx)

	eg.Go(func() error {
		t := time.Now()
		cr := s.fetchCluster(ctx2)
		clusterDur = time.Since(t)
		b, err := json.Marshal(cr)
		if err != nil {
			return err
		}
		clusterData = b
		return nil
	})
	eg.Go(func() error {
		var pr PipelineResponse
		pr, pt = s.fetchPipeline(ctx2)
		b, err := json.Marshal(pr)
		if err != nil {
			return err
		}
		pipelineData = b
		return nil
	})
	eg.Go(func() error {
		t := time.Now()
		sr := s.fetchServices(ctx2)
		servicesDur = time.Since(t)
		b, err := json.Marshal(sr)
		if err != nil {
			return err
		}
		servicesData = b
		return nil
	})
	eg.Go(func() error {
		t := time.Now()
		lr := s.fetchLetterboxd(ctx2)
		letterboxdDur = time.Since(t)
		b, err := json.Marshal(lr)
		if err != nil {
			return err
		}
		letterboxdData = b
		return nil
	})
	eg.Go(func() error {
		t := time.Now()
		lp, err := s.github.LastPush(ctx2)
		if err != nil {
			slog.Warn("github last push", "error", err)
			lastPushDur = time.Since(t)
			return nil
		}
		// Chain homepage lookup here so it runs concurrently with cluster/pipeline/services.
		lastPushRepoName = lp.Repo
		lastPushedAt = lp.PushedAt
		repoURL = fmt.Sprintf("https://github.com/%s/%s", s.owner, lp.Repo)
		if lp.Repo != "" {
			if hp, err := s.github.RepoHomepage(ctx2, lp.Repo); err == nil && hp != "" {
				repoURL = hp
			}
		}
		lastPushDur = time.Since(t)
		return nil
	})

	if err := eg.Wait(); err != nil {
		slog.Warn("stats aggregation partial error", "error", err)
	}

	var cluster ClusterResponse
	var pipeline PipelineResponse
	var services ServicesResponse
	var letterboxd LetterboxdResponse

	if clusterData != nil {
		_ = json.Unmarshal(clusterData, &cluster)
	}
	if pipelineData != nil {
		_ = json.Unmarshal(pipelineData, &pipeline)
	}
	if servicesData != nil {
		_ = json.Unmarshal(servicesData, &services)
	}
	if letterboxdData != nil {
		_ = json.Unmarshal(letterboxdData, &letterboxd)
	}

	stats := StatsResponse{
		CachedAt: time.Now().UTC().Truncate(time.Second),
		Cluster:  cluster,
		Pipeline: pipeline,
		Services: services,
		LastWorkedOn: LastWorkedOn{
			Repo:     lastPushRepoName,
			RepoURL:  repoURL,
			PushedAt: lastPushedAt,
		},
		Letterboxd: letterboxd,
	}

	data, err := json.Marshal(stats)
	if err != nil {
		slog.Warn("stats marshal error", "error", err)
		data = []byte(`{}`)
	}

	w.Header().Set("Server-Timing", fmt.Sprintf(
		"cluster;desc=\"Prometheus+Alertmanager\";dur=%.0f, services;desc=\"UptimeKuma\";dur=%.0f, last_push;desc=\"GitHub LastPush+Homepage\";dur=%.0f, letterboxd;desc=\"Letterboxd RSS\";dur=%.0f, ",
		float64(clusterDur.Milliseconds()),
		float64(servicesDur.Milliseconds()),
		float64(lastPushDur.Milliseconds()),
		float64(letterboxdDur.Milliseconds()),
	)+pipelineServerTiming(pt))

	expires := s.cache.Set("stats", data, ttlStats)
	writeCachedJSON(w, r, data, expires)
}

func (s *Server) handleCluster(w http.ResponseWriter, r *http.Request) {
	if data, expires, ok := s.cache.Get("cluster"); ok {
		w.Header().Set("Server-Timing", "cluster;desc=\"cached\";dur=0")
		writeCachedJSON(w, r, data, expires)
		return
	}

	t := time.Now()
	cr := s.fetchCluster(r.Context())
	w.Header().Set("Server-Timing", fmt.Sprintf("cluster;desc=\"Prometheus+Alertmanager\";dur=%.0f", float64(time.Since(t).Milliseconds())))

	data, err := json.Marshal(cr)
	if err != nil {
		slog.Warn("cluster marshal error", "error", err)
		data = []byte(`{}`)
	}

	expires := s.cache.Set("cluster", data, ttlCluster)
	writeCachedJSON(w, r, data, expires)
}

func (s *Server) fetchCluster(ctx context.Context) ClusterResponse {
	var (
		cpuUsage        float64
		memUsed         float64
		memTotal        float64
		diskUsed        float64
		load1           float64
		nodeUptime      float64
		podsRunning     float64
		podsUnhealthy   float64
		nsCount         float64
		restarts        float64
		certsHealthy    float64
		minCertExpiry   float64
		targetsUp       float64
		targetsDown     float64
		alertSummaryRaw sources.AlertSummary
	)

	eg, egCtx := errgroup.WithContext(ctx)

	eg.Go(func() error {
		v, err := s.prometheus.CPUUsage(egCtx)
		if err != nil {
			slog.Warn("prometheus cpu usage", "error", err)
			return nil
		}
		cpuUsage = v
		return nil
	})
	eg.Go(func() error {
		v, err := s.prometheus.MemUsed(egCtx)
		if err != nil {
			slog.Warn("prometheus mem used", "error", err)
			return nil
		}
		memUsed = v
		return nil
	})
	eg.Go(func() error {
		v, err := s.prometheus.MemTotal(egCtx)
		if err != nil {
			slog.Warn("prometheus mem total", "error", err)
			return nil
		}
		memTotal = v
		return nil
	})
	eg.Go(func() error {
		v, err := s.prometheus.DiskUsed(egCtx)
		if err != nil {
			slog.Warn("prometheus disk used", "error", err)
			return nil
		}
		diskUsed = v
		return nil
	})
	eg.Go(func() error {
		v, err := s.prometheus.Load1(egCtx)
		if err != nil {
			slog.Warn("prometheus load1", "error", err)
			return nil
		}
		load1 = v
		return nil
	})
	eg.Go(func() error {
		v, err := s.prometheus.NodeUptimeSeconds(egCtx)
		if err != nil {
			slog.Warn("prometheus node uptime", "error", err)
			return nil
		}
		nodeUptime = v
		return nil
	})
	eg.Go(func() error {
		v, err := s.prometheus.PodsRunning(egCtx)
		if err != nil {
			slog.Warn("prometheus pods running", "error", err)
			return nil
		}
		podsRunning = v
		return nil
	})
	eg.Go(func() error {
		v, err := s.prometheus.PodsUnhealthy(egCtx)
		if err != nil {
			slog.Warn("prometheus pods unhealthy", "error", err)
			return nil
		}
		podsUnhealthy = v
		return nil
	})
	eg.Go(func() error {
		v, err := s.prometheus.NamespaceCount(egCtx)
		if err != nil {
			slog.Warn("prometheus namespace count", "error", err)
			return nil
		}
		nsCount = v
		return nil
	})
	eg.Go(func() error {
		v, err := s.prometheus.RestartCount24h(egCtx)
		if err != nil {
			slog.Warn("prometheus restart count", "error", err)
			return nil
		}
		restarts = v
		return nil
	})
	eg.Go(func() error {
		v, err := s.prometheus.CertsHealthy(egCtx)
		if err != nil {
			slog.Warn("prometheus certs healthy", "error", err)
			return nil
		}
		certsHealthy = v
		return nil
	})
	eg.Go(func() error {
		v, err := s.prometheus.MinCertExpiryDays(egCtx)
		if err != nil {
			slog.Warn("prometheus min cert expiry", "error", err)
			return nil
		}
		minCertExpiry = v
		return nil
	})
	eg.Go(func() error {
		v, err := s.prometheus.TargetsUp(egCtx)
		if err != nil {
			slog.Warn("prometheus targets up", "error", err)
			return nil
		}
		targetsUp = v
		return nil
	})
	eg.Go(func() error {
		v, err := s.prometheus.TargetsDown(egCtx)
		if err != nil {
			slog.Warn("prometheus targets down", "error", err)
			return nil
		}
		targetsDown = v
		return nil
	})
	eg.Go(func() error {
		summary, err := s.alertmanager.ActiveAlerts(egCtx)
		if err != nil {
			slog.Warn("alertmanager active alerts", "error", err)
			s.setUpstreamHealth("alertmanager", false)
			return nil
		}
		alertSummaryRaw = summary
		s.setUpstreamHealth("alertmanager", true)
		return nil
	})

	_ = eg.Wait()

	uptimeSecs := int64(nodeUptime)
	s.setUpstreamHealth("prometheus", cpuUsage != 0 || memTotal != 0)

	return ClusterResponse{
		CPUUsagePct:       roundTo(cpuUsage, 1),
		MemUsedBytes:      int64(memUsed),
		MemTotalBytes:     int64(memTotal),
		DiskUsedPct:       roundTo(diskUsed, 1),
		Load1:             roundTo(load1, 2),
		NodeUptimeDisplay: formatUptime(uptimeSecs),
		PodsRunning:       int(podsRunning),
		PodsUnhealthy:     int(podsUnhealthy),
		NamespaceCount:    int(nsCount),
		RestartCount24h:   int(restarts),
		CertsHealthy:      int(certsHealthy),
		MinCertExpiryDays: int(minCertExpiry),
		ActiveAlerts:      AlertSummary{Critical: alertSummaryRaw.Critical, Warning: alertSummaryRaw.Warning, Total: alertSummaryRaw.Total},
		TargetsUp:         int(targetsUp),
		TargetsDown:       int(targetsDown),
	}
}

func (s *Server) handlePipeline(w http.ResponseWriter, r *http.Request) {
	if data, expires, ok := s.cache.Get("pipeline"); ok {
		w.Header().Set("Server-Timing", "gh_pipeline;desc=\"cached\";dur=0")
		writeCachedJSON(w, r, data, expires)
		return
	}

	pr, pt := s.fetchPipeline(r.Context())
	w.Header().Set("Server-Timing", pipelineServerTiming(pt))

	data, err := json.Marshal(pr)
	if err != nil {
		slog.Warn("pipeline marshal error", "error", err)
		data = []byte(`{}`)
	}

	expires := s.cache.Set("pipeline", data, ttlPipeline)
	writeCachedJSON(w, r, data, expires)
}

type pipelineTiming struct {
	runs      time.Duration
	images    time.Duration
	homepages time.Duration
	versions  time.Duration
	cosign    time.Duration
}

func pipelineServerTiming(pt pipelineTiming) string {
	return fmt.Sprintf(
		"gh_runs;desc=\"WorkflowRuns\";dur=%.0f, gh_images;desc=\"ImageManifests\";dur=%.0f, gh_homepages;desc=\"RepoHomepages\";dur=%.0f, gh_versions;desc=\"CurrentVersions\";dur=%.0f, gh_cosign;desc=\"CosignChecks\";dur=%.0f",
		float64(pt.runs.Milliseconds()),
		float64(pt.images.Milliseconds()),
		float64(pt.homepages.Milliseconds()),
		float64(pt.versions.Milliseconds()),
		float64(pt.cosign.Milliseconds()),
	)
}

func (s *Server) fetchPipeline(ctx context.Context) (PipelineResponse, pipelineTiming) {
	type repoRuns struct {
		repo string
		runs []sources.WorkflowRun
	}
	type repoImage struct {
		repo      string
		digest    string
		sizeBytes int64
	}

	var pt pipelineTiming

	runsCh := make([]repoRuns, len(s.managedRepos))
	imagesCh := make([]repoImage, len(s.managedRepos))
	homepagesCh := make([]string, len(s.managedRepos))

	// Phase 1: workflow runs, image manifests, repo homepages — all in parallel.
	var wg12 sync.WaitGroup
	wg12.Add(3)
	go func() {
		defer wg12.Done()
		t := time.Now()
		eg, egCtx := errgroup.WithContext(ctx)
		for i, repo := range s.managedRepos {
			i, repo := i, repo
			eg.Go(func() error {
				runs, err := s.github.WorkflowRuns(egCtx, repo)
				if err != nil {
					slog.Warn("github workflow runs", "repo", repo, "error", err)
					runsCh[i] = repoRuns{repo: repo}
					return nil
				}
				runsCh[i] = repoRuns{repo: repo, runs: runs}
				return nil
			})
		}
		_ = eg.Wait()
		pt.runs = time.Since(t)
	}()
	go func() {
		defer wg12.Done()
		t := time.Now()
		eg, egCtx := errgroup.WithContext(ctx)
		for i, repo := range s.managedRepos {
			i, repo := i, repo
			eg.Go(func() error {
				digest, sizeBytes, err := s.github.ImageManifest(egCtx, repo)
				if err != nil {
					slog.Warn("github image manifest", "repo", repo, "error", err)
					imagesCh[i] = repoImage{repo: repo}
					return nil
				}
				imagesCh[i] = repoImage{repo: repo, digest: digest, sizeBytes: sizeBytes}
				return nil
			})
		}
		_ = eg.Wait()
		pt.images = time.Since(t)
	}()
	go func() {
		defer wg12.Done()
		t := time.Now()
		eg, egCtx := errgroup.WithContext(ctx)
		for i, repo := range s.managedRepos {
			i, repo := i, repo
			eg.Go(func() error {
				hp, err := s.github.RepoHomepage(egCtx, repo)
				if err != nil {
					slog.Warn("github repo homepage", "repo", repo, "error", err)
					return nil
				}
				homepagesCh[i] = hp
				return nil
			})
		}
		_ = eg.Wait()
		pt.homepages = time.Since(t)
	}()
	wg12.Wait()

	// Map repo -> digest for version and cosign lookups.
	digestMap := make(map[string]string, len(s.managedRepos))
	sizeMap := make(map[string]int64, len(s.managedRepos))
	for _, img := range imagesCh {
		digestMap[img.repo] = img.digest
		sizeMap[img.repo] = img.sizeBytes
	}

	// Phase 2: version lookup and cosign check in parallel.
	versionMap := make(map[string]string, len(s.managedRepos))
	cosignChecked := make([]bool, len(s.managedRepos))
	var wg34 sync.WaitGroup
	wg34.Add(2)
	go func() {
		defer wg34.Done()
		t := time.Now()
		eg, egCtx := errgroup.WithContext(ctx)
		for _, repo := range s.managedRepos {
			repo := repo
			eg.Go(func() error {
				digest := digestMap[repo]
				if digest == "" {
					return nil
				}
				ver, err := s.github.CurrentVersion(egCtx, repo)
				if err != nil {
					slog.Warn("github current version", "repo", repo, "error", err)
					return nil
				}
				versionMap[repo] = ver
				return nil
			})
		}
		_ = eg.Wait()
		pt.versions = time.Since(t)
	}()
	go func() {
		defer wg34.Done()
		t := time.Now()
		eg, egCtx := errgroup.WithContext(ctx)
		for i, repo := range s.managedRepos {
			i, repo := i, repo
			eg.Go(func() error {
				digest := digestMap[repo]
				if digest == "" {
					return nil
				}
				signed, err := s.github.IsCosignSigned(egCtx, digest)
				if err != nil {
					slog.Warn("github cosign check", "repo", repo, "error", err)
					return nil
				}
				cosignChecked[i] = signed
				return nil
			})
		}
		_ = eg.Wait()
		pt.cosign = time.Since(t)
	}()
	wg34.Wait()

	cosignMap := make(map[string]bool, len(s.managedRepos))
	for i, repo := range s.managedRepos {
		cosignMap[repo] = cosignChecked[i]
	}

	now := time.Now()
	cutoff := now.AddDate(0, 0, -30)

	var (
		totalDeploySeconds     int
		successfulWithDuration int
		totalSuccessful        int
		totalCompleted         int
		totalDeploys30d        int
		repos                  []RepoSummary
	)

	runsMap := make(map[string][]sources.WorkflowRun, len(s.managedRepos))
	for _, rr := range runsCh {
		runsMap[rr.repo] = rr.runs
	}

	for i, repo := range s.managedRepos {
		runs := runsMap[repo]

		var lastRunConclusion string
		var lastRunSeconds int
		var lastRunAt time.Time
		for j, run := range runs {
			// GitHub's Actions retention policy (effective 2026-10-01) now
			// sweeps up and purges workflow run data older than the retention
			// window, and that sweep bumps the run's updated_at even though
			// nothing about the run's actual execution changed. A run can
			// never be swept before it's crossed that retention floor, so
			// restricting duration math to runs created within our existing
			// 30-day cutoff (same one DeploysLast30Days uses) keeps corrupted
			// updated_at values out of the average without guessing at a
			// duration ceiling.
			dur := int(run.UpdatedAt.Sub(runDurationStart(run)).Seconds())
			trustedDur := run.CreatedAt.After(cutoff) && dur > 0

			if j == 0 {
				lastRunConclusion = run.Conclusion
				lastRunAt = run.CreatedAt
				if run.Status == "completed" && trustedDur {
					lastRunSeconds = dur
				}
			}
			if run.Status == "completed" {
				totalCompleted++
				if run.Conclusion == "success" {
					totalSuccessful++
					if trustedDur {
						totalDeploySeconds += dur
						successfulWithDuration++
					}
				}
			}
			if run.CreatedAt.After(cutoff) && run.Conclusion == "success" {
				totalDeploys30d++
			}
		}

		repoURL := homepagesCh[i]
		if repoURL == "" {
			repoURL = fmt.Sprintf("https://github.com/%s/%s", s.owner, repo)
		}

		repos = append(repos, RepoSummary{
			Name:              repo,
			RepoURL:           repoURL,
			CurrentVersion:    versionMap[repo],
			ImageSizeDisplay:  formatBytes(sizeMap[repo]),
			CosignVerified:    cosignMap[repo],
			LastRunConclusion: lastRunConclusion,
			LastRunSeconds:    lastRunSeconds,
			LastRunAt:         lastRunAt,
		})
	}

	var avgDeploySeconds int
	if successfulWithDuration > 0 {
		avgDeploySeconds = totalDeploySeconds / successfulWithDuration
	}
	var successRatePct float64
	if totalCompleted > 0 {
		successRatePct = roundTo(float64(totalSuccessful)/float64(totalCompleted)*100, 0)
	}

	s.setUpstreamHealth("github", len(allWorkflowRuns(runsMap)) > 0)

	return PipelineResponse{
		AvgDeployDisplay:     formatDuration(avgDeploySeconds),
		DeploysLast30Days:    totalDeploys30d,
		DeploySuccessRatePct: successRatePct,
		Repos:                repos,
	}, pt
}

func allWorkflowRuns(m map[string][]sources.WorkflowRun) []sources.WorkflowRun {
	var all []sources.WorkflowRun
	for _, v := range m {
		all = append(all, v...)
	}
	return all
}

func (s *Server) handleServices(w http.ResponseWriter, r *http.Request) {
	if data, expires, ok := s.cache.Get("services"); ok {
		w.Header().Set("Server-Timing", "services;desc=\"cached\";dur=0")
		writeCachedJSON(w, r, data, expires)
		return
	}

	t := time.Now()
	sr := s.fetchServices(r.Context())
	w.Header().Set("Server-Timing", fmt.Sprintf("services;desc=\"UptimeKuma\";dur=%.0f", float64(time.Since(t).Milliseconds())))

	data, err := json.Marshal(sr)
	if err != nil {
		slog.Warn("services marshal error", "error", err)
		data = []byte(`{}`)
	}

	expires := s.cache.Set("services", data, ttlServices)
	writeCachedJSON(w, r, data, expires)
}

func (s *Server) fetchServices(ctx context.Context) ServicesResponse {
	var (
		monitors  []sources.MonitorInfo
		heartbeat sources.UptimeKumaHeartbeat
	)

	eg, egCtx := errgroup.WithContext(ctx)
	eg.Go(func() error {
		m, err := s.uptimeKuma.StatusPage(egCtx, "default")
		if err != nil {
			slog.Warn("uptime kuma status page", "error", err)
			s.setUpstreamHealth("uptime_kuma", false)
			return nil
		}
		monitors = m
		s.setUpstreamHealth("uptime_kuma", true)
		return nil
	})
	eg.Go(func() error {
		hb, err := s.uptimeKuma.Heartbeat(egCtx, "default")
		if err != nil {
			slog.Warn("uptime kuma heartbeat", "error", err)
			return nil
		}
		heartbeat = hb
		return nil
	})
	_ = eg.Wait()

	var (
		serviceStatuses []ServiceStatus
		totalUptime30d  float64
		totalUptime24h  float64
		servicesUp      int
		servicesDown    int
	)

	// Fetch 30-day uptime for each monitor in parallel via the badge API.
	uptime30dMap := make(map[int]float64, len(monitors))
	var badgeMu sync.Mutex
	var badgeWg sync.WaitGroup
	for _, mon := range monitors {
		mon := mon
		badgeWg.Add(1)
		go func() {
			defer badgeWg.Done()
			pct, err := s.uptimeKuma.UptimeBadge(ctx, mon.ID, 720)
			if err != nil {
				slog.Warn("uptime kuma 30d badge", "monitor", mon.ID, "error", err)
				return
			}
			badgeMu.Lock()
			uptime30dMap[mon.ID] = pct
			badgeMu.Unlock()
		}()
	}
	badgeWg.Wait()

	for _, mon := range monitors {
		idStr := strconv.Itoa(mon.ID)
		uptime24h := heartbeat.UptimeList[idStr+"_24"]
		uptime30d := uptime30dMap[mon.ID]

		up := uptime24h > 0.95

		var avgPingMs int
		entries := heartbeat.HeartbeatList[idStr]
		if len(entries) > 0 {
			start := len(entries) - 10
			if start < 0 {
				start = 0
			}
			var pingSum, pingCount int
			for _, e := range entries[start:] {
				if e.Ping > 0 {
					pingSum += e.Ping
					pingCount++
				}
			}
			if pingCount > 0 {
				avgPingMs = pingSum / pingCount
			}
		}

		ss := ServiceStatus{
			Name:      mon.Name,
			Uptime24h: roundTo(uptime24h, 4), // fraction; shown as a percent to 2 places
			Up:        up,
			AvgPingMs: avgPingMs,
		}
		serviceStatuses = append(serviceStatuses, ss)
		totalUptime30d += uptime30d
		totalUptime24h += uptime24h
		if up {
			servicesUp++
		} else {
			servicesDown++
		}
	}

	var uptime30DayPct, uptime24HourPct float64
	if len(serviceStatuses) > 0 {
		uptime30DayPct = (totalUptime30d / float64(len(serviceStatuses))) * 100
		uptime24HourPct = (totalUptime24h / float64(len(serviceStatuses))) * 100
	}

	if serviceStatuses == nil {
		serviceStatuses = []ServiceStatus{}
	}

	return ServicesResponse{
		Uptime30DayPct:  roundTo(uptime30DayPct, 2),
		Uptime24HourPct: roundTo(uptime24HourPct, 2),
		ServicesUp:      servicesUp,
		ServicesDown:    servicesDown,
		Services:        serviceStatuses,
	}
}

func (s *Server) setUpstreamHealth(name string, healthy bool) {
	s.upstreamMu.Lock()
	defer s.upstreamMu.Unlock()
	switch name {
	case "prometheus":
		s.upstreams.Prometheus = healthy
	case "alertmanager":
		s.upstreams.Alertmanager = healthy
	case "uptime_kuma":
		s.upstreams.UptimeKuma = healthy
	case "github":
		s.upstreams.GitHub = healthy
	case "letterboxd":
		s.upstreams.Letterboxd = healthy
	}
}

func (s *Server) handleLetterboxd(w http.ResponseWriter, r *http.Request) {
	if data, ok := s.cache.Get("letterboxd"); ok {
		w.Header().Set("Server-Timing", "letterboxd;desc=\"cached\";dur=0")
		writeJSON(w, data)
		return
	}

	t := time.Now()
	lr := s.fetchLetterboxd(r.Context())
	w.Header().Set("Server-Timing", fmt.Sprintf("letterboxd;desc=\"Letterboxd RSS\";dur=%.0f", float64(time.Since(t).Milliseconds())))

	data, err := json.Marshal(lr)
	if err != nil {
		slog.Warn("letterboxd marshal error", "error", err)
		data = []byte(`{}`)
	}

	s.cache.Set("letterboxd", data, ttlLetterboxd)
	writeJSON(w, data)
}

func (s *Server) fetchLetterboxd(ctx context.Context) LetterboxdResponse {
	movies, err := s.letterboxd.RecentMovies(ctx)
	if err != nil {
		slog.Warn("letterboxd recent movies", "error", err)
		s.setUpstreamHealth("letterboxd", false)
		return LetterboxdResponse{RecentMovies: []MovieEntry{}}
	}
	s.setUpstreamHealth("letterboxd", true)

	entries := make([]MovieEntry, 0, len(movies))
	for _, m := range movies {
		entries = append(entries, MovieEntry{
			Title:     m.Title,
			Year:      m.Year,
			Rating:    m.Rating,
			WatchedAt: m.WatchedAt,
			URL:       m.URL,
			PosterURL: m.PosterURL,
		})
	}
	return LetterboxdResponse{RecentMovies: entries}
}
