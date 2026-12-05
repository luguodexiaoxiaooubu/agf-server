package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	goruntime "runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"server/config"
	"server/gm"
	"server/logging"
	"server/network"
	"server/pb"
	"server/storage"
)

const (
	defaultTCPAddr  = ":40007"
	defaultHTTPAddr = ":40080"
	defaultGMAddr   = "127.0.0.1:40090"

	tcpFallbackRetriesDesktop  = 2
	tcpFallbackDelayDesktop    = 350 * time.Millisecond
	httpFallbackRetriesDesktop = 3
	httpFallbackDelayDesktop   = 400 * time.Millisecond

	// On Android, give primary ports (:40007 / :40080) extra teardown retries during
	// in-process stop->start or watchdog recovery so ports stay pinned instead of drifting.
	tcpFallbackRetriesAndroid  = 5
	tcpFallbackDelayAndroid    = 300 * time.Millisecond
	httpFallbackRetriesAndroid = 5
	httpFallbackDelayAndroid   = 350 * time.Millisecond

	pprofStopTimeout        = 3 * time.Second
	gmStopTimeoutDesktop    = 5 * time.Second
	httpDrainTimeoutDesktop = 10 * time.Second
	// On Android, Service stop/onDestroy must persist SQLite before the OS watchdog kills the process.
	gmStopTimeoutAndroid    = 1500 * time.Millisecond
	httpDrainTimeoutAndroid = 2200 * time.Millisecond

	defaultAndroidGCPercent        = 35
	defaultAndroidMemLimitBytes    = int64(192 << 20)
	defaultAndroidIdleReclaimAfter = 45 * time.Second
	defaultAndroidIdleReclaimMinB  = uint64(16 << 20)
	defaultDesktopIdleReclaimAfter = 2 * time.Minute
	defaultDesktopIdleReclaimMinB  = uint64(64 << 20)
)

var (
	tcpFallbackPorts  = []int{40008, 40009, 40010, 40011, 40012, 40013, 40014, 40015, 40016}
	httpFallbackPorts = []int{40081, 40082, 40083, 40084, 40085}
)

// ServerRuntimeInfo reports the actual bound endpoints once RunServer finishes startup.
type ServerRuntimeInfo struct {
	TCPAddr  string
	TCPPort  int
	HTTPAddr string
	HTTPPort int
	GMAddr   string
	Version  string
}

// RunOptions controls RunServer lifecycle and integration hooks (desktop CLI, Android JNI, tests).
type RunOptions struct {
	// Store overrides storage.GetStore() when non-nil (primarily for isolated tests).
	Store *storage.Store
	// ExtraLogOutput receives every stdlib log / slog line while the server is running.
	ExtraLogOutput io.Writer
	// DisableClientBridge forces the ADB client logcat bridge off regardless of env.
	DisableClientBridge bool
	// DisableGM skips starting the GM web server when true.
	DisableGM bool
	// FreezeStoreOnShutdown calls CancelPendingSnapshot() (permanent store freeze) before Save().
	// Standalone desktop main() sets true; reusable in-process runners (Android JNI, restart tests)
	// leave it false so Store remains writable across Stop -> Start cycles in the same process.
	FreezeStoreOnShutdown bool
	// AllowPortFallback overrides AGF_PORT_FALLBACK when non-nil.
	AllowPortFallback *bool
	// OnReady is invoked once TCP, HTTP, and (if enabled) GM listeners are active.
	OnReady func(info ServerRuntimeInfo)
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBool(key string) bool {
	v := strings.TrimSpace(os.Getenv(key))
	return strings.EqualFold(v, "1") || strings.EqualFold(v, "true")
}

func resolveAllowPortFallback(opts RunOptions) bool {
	if opts.AllowPortFallback != nil {
		return *opts.AllowPortFallback
	}
	if raw := strings.TrimSpace(os.Getenv("AGF_PORT_FALLBACK")); raw != "" {
		return strings.EqualFold(raw, "1") || strings.EqualFold(raw, "true")
	}
	return goruntime.GOOS == "android"
}

func resolveAllowTCPPortFallback(opts RunOptions) bool {
	return resolveAllowTCPPortFallbackForOS(opts, goruntime.GOOS)
}

func resolveAllowTCPPortFallbackForOS(opts RunOptions, goos string) bool {
	if opts.AllowPortFallback != nil {
		return *opts.AllowPortFallback
	}
	if raw := strings.TrimSpace(os.Getenv("AGF_TCP_PORT_FALLBACK")); raw != "" {
		return strings.EqualFold(raw, "1") || strings.EqualFold(raw, "true")
	}
	if raw := strings.TrimSpace(os.Getenv("AGF_PORT_FALLBACK")); strings.EqualFold(raw, "1") || strings.EqualFold(raw, "true") {
		return true
	}
	if goos == "android" {
		return true
	}
	return resolveAllowPortFallback(opts)
}

func parseGoMemLimitBytes(raw string) (int64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if strings.EqualFold(s, "off") {
		return -1, true
	}
	s = strings.ToLower(s)
	multipliers := []struct {
		suffix string
		mult   int64
	}{
		{"gib", 1 << 30},
		{"mib", 1 << 20},
		{"kib", 1 << 10},
		{"gb", 1000 * 1000 * 1000},
		{"mb", 1000 * 1000},
		{"kb", 1000},
		{"g", 1 << 30},
		{"m", 1 << 20},
		{"k", 1 << 10},
		{"b", 1},
	}
	for _, m := range multipliers {
		if strings.HasSuffix(s, m.suffix) {
			numStr := strings.TrimSpace(strings.TrimSuffix(s, m.suffix))
			n, err := strconv.ParseInt(numStr, 10, 64)
			if err != nil || n <= 0 {
				return 0, false
			}
			return n * m.mult, true
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func applyRuntimeMemoryTuning() {
	if goruntime.GOOS != "android" {
		return
	}
	gcPercent := defaultAndroidGCPercent
	if rawGOGC := strings.TrimSpace(os.Getenv("GOGC")); rawGOGC != "" {
		if strings.EqualFold(rawGOGC, "off") {
			gcPercent = -1
		} else if parsed, err := strconv.Atoi(rawGOGC); err == nil && parsed > 0 {
			gcPercent = parsed
		}
	}
	debug.SetGCPercent(gcPercent)

	memLimit := defaultAndroidMemLimitBytes
	if parsed, ok := parseGoMemLimitBytes(os.Getenv("GOMEMLIMIT")); ok {
		memLimit = parsed
	}
	if memLimit > 0 {
		debug.SetMemoryLimit(memLimit)
	}
}

func applyWorkDirIfConfigured() {
	workDir := strings.TrimSpace(os.Getenv("AGF_WORKDIR"))
	if workDir == "" && goruntime.GOOS == "android" {
		if envData := strings.TrimSpace(os.Getenv("AGF_DATA_DIR")); envData != "" {
			workDir = filepath.Dir(envData)
		}
	}
	if workDir != "" {
		if err := os.Chdir(workDir); err != nil {
			log.Printf("[INIT] chdir(%s) failed: %v", workDir, err)
		}
	}
}

func resolveGMDataDirs() (gmDataDir, gmIconDir string) {
	gmDataDir = filepath.Join("data", "gm")
	if envData := strings.TrimSpace(os.Getenv("AGF_DATA_DIR")); envData != "" {
		gmDataDir = filepath.Join(envData, "gm")
		return gmDataDir, filepath.Join(gmDataDir, "icons")
	}
	if executablePath, err := os.Executable(); err != nil {
		log.Printf("[GM] failed to locate executable; using relative data directory %s: %v", gmDataDir, err)
	} else {
		gmDataDir = filepath.Join(filepath.Dir(executablePath), "data", "gm")
	}
	return gmDataDir, ""
}

// runStartupMigrations runs idempotent save-data normalizations once config tables are available.
// Order matters: equip main-attr normalizers must run before RefreshAllCombat.
func runStartupMigrations(store *storage.Store, cfg *config.ConfigManager) {
	// batch4 P2-3：存量支援战姬 show_id 归一化（0/悬空 → SupportagData.showAG）。
	if fixed := store.NormalizeSupportGirlShowIDs(cfg); fixed > 0 {
		log.Printf("[STORE] 支援战姬 ShowID 归一化：修正 %d 行", fixed)
	}
	// t5：存档载入早于配表初始化，对存量装备补一次主属性归一（只补空不覆盖已有数值）。
	store.EnsureEquipMainAttrsNormalized()
	// t107：存量装备主属性「成长」纠正（按增强等级重算，且只在重算值更大时写入）。
	store.EnsureEquipMainAttrGrowthNormalized()
	// t242：存量觉醒技能自愈（按 AwakeData 回放，幂等，正常档零改动）。
	store.EnsureAwakeSkillsNormalized()
	// 存量指挥官经验上限归一化：对齐原始配表 PlayerlevelData_Xls（幂等，正常档零改动）。
	store.EnsurePlayerLevelExpNormalized()
	// t107：存量战姬战力重算；必须在主属性纠正之后跑，否则固化错误装配。
	store.RefreshAllCombat()
}

func resolveIdleReclaimParams() (time.Duration, uint64) {
	idleAfter := defaultDesktopIdleReclaimAfter
	minHeapIdle := defaultDesktopIdleReclaimMinB
	if goruntime.GOOS == "android" {
		idleAfter = defaultAndroidIdleReclaimAfter
		minHeapIdle = defaultAndroidIdleReclaimMinB
	}
	if raw := strings.TrimSpace(os.Getenv("AGF_IDLE_RECLAIM_SEC")); raw != "" {
		if sec, err := strconv.Atoi(raw); err == nil && sec > 0 {
			idleAfter = time.Duration(sec) * time.Second
		}
	}
	return idleAfter, minHeapIdle
}

func convertNetworkCmdStats(src []network.CmdMetricSnapshot) []gm.RuntimeCmdStat {
	out := make([]gm.RuntimeCmdStat, 0, len(src))
	for _, c := range src {
		out = append(out, gm.RuntimeCmdStat{
			Transport: c.Transport,
			CmdID:     c.CmdID,
			Count:     c.Count,
			Errors:    c.Errors,
			SlowCount: c.SlowCount,
			TotalMS:   c.TotalMS,
			AvgMS:     c.AvgMS,
			MaxMS:     c.MaxMS,
			P95MS:     c.P95MS,
		})
	}
	return out
}

func buildGMRuntimeStats(store *storage.Store, tcpServer *network.TCPServer) gm.RuntimeStatsSnapshot {
	netSnap := network.MetricsSnapshot()
	activeConns := netSnap.TCPActiveConns
	var onlineCount, activeBattles int
	if tcpServer != nil {
		activeConns = int64(tcpServer.ActiveConnCount())
		onlineCount = tcpServer.GMOnlineCount()
		activeBattles = tcpServer.GMActiveBattleCount()
	}
	var playerCount int
	if store != nil {
		playerCount = store.PlayerCount()
	}
	return gm.RuntimeStatsSnapshot{
		CapturedAt:     time.Now().UTC().Format(time.RFC3339),
		VersionSummary: logging.VersionSummary(),
		GoVersion:      goruntime.Version(),
		GOOS:           goruntime.GOOS,
		GOARCH:         goruntime.GOARCH,
		NumCPU:         goruntime.NumCPU(),
		NumGoroutine:   goruntime.NumGoroutine(),
		PlayerCount:    playerCount,
		OnlineCount:    onlineCount,
		ActiveBattles:  activeBattles,
		Memory:         gm.CollectDefaultMemoryStats(),
		Network: gm.RuntimeNetworkStats{
			HTTPTotal:        netSnap.HTTPTotal,
			HTTPErrors:       netSnap.HTTPErrors,
			HTTPSlow:         netSnap.HTTPSlow,
			HTTPRateLimited:  netSnap.HTTPRateLimited,
			TCPTotal:         netSnap.TCPTotal,
			TCPErrors:        netSnap.TCPErrors,
			TCPSlow:          netSnap.TCPSlow,
			TCPActiveConns:   activeConns,
			TCPRejectedConns: netSnap.TCPRejectedConns,
			TCPIdleTimeouts:  netSnap.TCPIdleTimeouts,
			SlowHTTPThreshMS: netSnap.SlowHTTPThreshMS,
			SlowTCPThreshMS:  netSnap.SlowTCPThreshMS,
			TopByLatency:     convertNetworkCmdStats(netSnap.TopByLatency),
			TopByCount:       convertNetworkCmdStats(netSnap.TopByCount),
		},
		Extra: map[string]any{
			"storage": storage.GetPersistenceStats(),
			"config":  config.GetLoadStats(),
		},
	}
}

// RunServer initializes logging, storage, configs, TCP/HTTP/GM listeners, blocks until ctx is
// cancelled, and then drains every listener and flushes SQLite cleanly without calling os.Exit.
// Safe to call multiple times sequentially in the same process (e.g., Android JNI restart).
func RunServer(ctx context.Context, opts RunOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, runCancel := context.WithCancel(ctx)
	defer runCancel()

	applyWorkDirIfConfigured()
	applyRuntimeMemoryTuning()

	// Both log files live under the resolved logs directory, independently of cwd.
	logs, err := logging.Setup()
	if err != nil {
		return fmt.Errorf("Failed to initialize logs: %w", err)
	}
	if opts.ExtraLogOutput != nil {
		logs.AddOutput(opts.ExtraLogOutput)
	}
	defer func() {
		logs.Close()
		log.SetOutput(os.Stderr)
	}()
	if !opts.DisableClientBridge {
		logs.StartClientBridge()
	}

	versionStr := logging.VersionSummary()
	log.Println("==================================================")
	log.Printf(" AGFNEO Game Server Starting... (%s)", versionStr)
	log.Println("==================================================")

	idleAfter, minHeapIdle := resolveIdleReclaimParams()
	logging.StartIdleMemoryReclaimer(runCtx, idleAfter, minHeapIdle)

	pb.ReloadCurrencyCatalog()
	config.PreloadGeneratedTables()
	storage.ReloadProfileTables()
	gm.ReloadGMCatalogTranslations()

	store := opts.Store
	if store == nil {
		store = storage.GetStore()
	}
	cfgMgr := config.GetConfigManager()
	runStartupMigrations(store, cfgMgr)

	// t6：新技能引擎适配注册入口。默认（G1–G5 未闭合）不注册任何槽位，
	// 6017/6019/6022/6028/HTTP/终局全部保持原实现；离线实例不走这里。
	skillfwBootstrap()

	gmDataDir, gmIconDir := resolveGMDataDirs()
	if err := cfgMgr.LoadOperationOverrides(filepath.Join(gmDataDir, "operations.json")); err != nil {
		return fmt.Errorf("[GM] failed to load operational settings: %w", err)
	}
	if goruntime.GOOS == "android" {
		debug.FreeOSMemory()
	}

	allowHTTPPortFallback := resolveAllowPortFallback(opts)
	allowTCPPortFallback := resolveAllowTCPPortFallback(opts)
	tcpAddr := envOrDefault("AGF_TCP_ADDR", defaultTCPAddr)
	httpAddr := envOrDefault("AGF_HTTP_ADDR", defaultHTTPAddr)

	config.SetBoundTCPPort(0)
	config.SetBoundHTTPPort(0, 0)

	tcpRetries, tcpDelay := tcpFallbackRetriesDesktop, tcpFallbackDelayDesktop
	httpRetries, httpDelay := httpFallbackRetriesDesktop, httpFallbackDelayDesktop
	if goruntime.GOOS == "android" {
		tcpRetries, tcpDelay = tcpFallbackRetriesAndroid, tcpFallbackDelayAndroid
		httpRetries, httpDelay = httpFallbackRetriesAndroid, httpFallbackDelayAndroid
	}

	// 1. Start TCP Socket Server (default :40007)
	tcpServer := network.NewTCPServer(tcpAddr, store)
	tcpPort, tcpFellBack, err := tcpServer.StartWithFallback(
		allowTCPPortFallback,
		tcpRetries,
		tcpDelay,
		tcpFallbackPorts,
	)
	if err != nil {
		return fmt.Errorf("[PORT_ERROR][TCP] Failed to start TCP server: %w", err)
	}
	if tcpPort > 0 {
		config.SetBoundTCPPort(int32(tcpPort))
	}
	boundTCPAddr := tcpAddr
	if a := tcpServer.Addr(); a != nil {
		boundTCPAddr = a.String()
	}
	if tcpFellBack {
		if boundTCPAddr == "" {
			boundTCPAddr = fmt.Sprintf(":%d", tcpPort)
		}
		log.Printf("[TCP] Socket Server listening on %s (fallback from %s)", boundTCPAddr, tcpAddr)
	} else {
		log.Printf("[TCP] Socket Server listening on %s", boundTCPAddr)
	}

	// 2. Start HTTP Gateway (default :40080)
	httpGateway := network.NewHTTPGateway(httpAddr, store)
	httpCfgPort, httpActualPort, httpFellBack, err := httpGateway.StartWithFallback(
		allowHTTPPortFallback,
		httpRetries,
		httpDelay,
		httpFallbackPorts,
	)
	if err != nil {
		_ = tcpServer.Stop()
		return fmt.Errorf("[PORT_ERROR][HTTP] Failed to start HTTP gateway: %w", err)
	}
	if httpActualPort > 0 {
		config.SetBoundHTTPPort(int32(httpCfgPort), int32(httpActualPort))
	}
	boundHTTPAddr := httpAddr
	if a := httpGateway.Addr(); a != nil {
		boundHTTPAddr = a.String()
	}
	if httpFellBack {
		if boundHTTPAddr == "" {
			boundHTTPAddr = fmt.Sprintf(":%d", httpActualPort)
		}
		log.Printf("[HTTP] Gateway listening on %s (/AppInterface?Z=1) (fallback from %s)", boundHTTPAddr, httpAddr)
	} else {
		log.Printf("[HTTP] Gateway listening on %s (/AppInterface?Z=1)", boundHTTPAddr)
	}

	var pprofServer *network.PprofServer
	if pprofAddr := strings.TrimSpace(os.Getenv("AGF_PPROF_ADDR")); pprofAddr != "" {
		ps, pprofErr := network.StartLoopbackPprof(pprofAddr)
		if pprofErr != nil {
			log.Printf("[PPROF] disabled: %v", pprofErr)
		} else if ps != nil {
			pprofServer = ps
			log.Printf("[PPROF] listening on http://%s/debug/pprof/", ps.Addr().String())
		}
	}

	var gmServer *gm.Server
	gmActual := ""
	if !opts.DisableGM {
		gmBackupDir := envOrDefault("GM_BACKUP_DIR", filepath.Join(gmDataDir, "backups"))
		gmAuditPath := envOrDefault("GM_AUDIT_PATH", filepath.Join(gmDataDir, "audit.jsonl"))
		gmAddr := envOrDefault("AGF_GM_ADDR", defaultGMAddr)
		gmAllowLAN := envBool("AGF_GM_ALLOW_LAN")

		var gmErr error
		gmServer, gmErr = gm.NewServer(store, cfgMgr, gm.Options{
			ListenAddr:        gmAddr,
			AllowLAN:          gmAllowLAN,
			CredentialPath:    filepath.Join(gmDataDir, "password.json"),
			BackupDir:         gmBackupDir,
			AuditPath:         gmAuditPath,
			IconDir:           gmIconDir,
			OnlineCount:       tcpServer.GMOnlineCount,
			ActiveBattleCount: tcpServer.GMActiveBattleCount,
			RuntimeStats: func() gm.RuntimeStatsSnapshot {
				return buildGMRuntimeStats(store, tcpServer)
			},
			NotifyRewards:    tcpServer.GMNotifyRewards,
			NotifyMailResult: tcpServer.GMNotifyMail,
			NotifyOperations: tcpServer.GMNotifyOperations,
			NotifyFleetPlan:  tcpServer.GMNotifyFleetPlan,
		})
		if gmErr != nil {
			log.Printf("[GM] initialization failed: %v", gmErr)
			gmServer = nil
		} else if startErr := gmServer.Start(); startErr != nil {
			log.Printf("[GM] %v", startErr)
			gmServer = nil
		} else {
			logs.AddOutput(gmServer.RuntimeLogWriter())
			gmActual = gmServer.ListenAddr()
			if gmActual == "" {
				gmActual = gmAddr
			}
			log.Printf("[GM] Web console listening on http://%s", gmActual)
		}
	}

	log.Println("Game Server initialized successfully. Waiting for connections...")
	if opts.OnReady != nil {
		opts.OnReady(ServerRuntimeInfo{
			TCPAddr:  boundTCPAddr,
			TCPPort:  tcpPort,
			HTTPAddr: boundHTTPAddr,
			HTTPPort: httpActualPort,
			GMAddr:   gmActual,
			Version:  versionStr,
		})
	}

	// Block until caller cancels ctx (SIGINT/SIGTERM on desktop, nativeStop on Android).
	<-runCtx.Done()

	log.Println("Shutting down servers...")
	// Stop accepting requests before taking the final store snapshot.
	if pprofServer != nil {
		stopCtx, cancel := context.WithTimeout(context.Background(), pprofStopTimeout)
		if err := pprofServer.Stop(stopCtx); err != nil {
			log.Printf("[PPROF] graceful shutdown failed: %v", err)
		}
		cancel()
	}
	gmStopTimeout := gmStopTimeoutDesktop
	httpDrainTimeout := httpDrainTimeoutDesktop
	if goruntime.GOOS == "android" {
		gmStopTimeout = gmStopTimeoutAndroid
		httpDrainTimeout = httpDrainTimeoutAndroid
	}
	if gmServer != nil {
		stopCtx, cancel := context.WithTimeout(context.Background(), gmStopTimeout)
		if err := gmServer.Stop(stopCtx); err != nil {
			log.Printf("[GM] graceful shutdown failed: %v", err)
		}
		cancel()
	}
	tcpStopErr := tcpServer.Stop()
	if tcpStopErr != nil {
		log.Printf("[TCP] graceful shutdown failed: %v", tcpStopErr)
	}
	httpStopErr := httpGateway.StopWithTimeout(httpDrainTimeout)
	if httpStopErr != nil {
		log.Printf("[HTTP] graceful shutdown failed; saving the current store snapshot: %v", httpStopErr)
	}

	if opts.FreezeStoreOnShutdown {
		store.CancelPendingSnapshot()
	} else {
		store.StopPendingSnapshot()
	}
	store.WaitPendingSnapshot()
	saveErr := store.Save()
	if saveErr != nil {
		log.Printf("[STORE] final save failed: %v", saveErr)
	} else {
		log.Println("[STORE] snapshot saved.")
	}
	if tcpStopErr == nil && httpStopErr == nil && saveErr == nil {
		log.Println("Server exited cleanly.")
	}
	return nil
}
